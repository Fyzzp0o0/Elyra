package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go-backend/internal/security"
	"go-backend/internal/store/repo"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

type flowUploadEnvelope struct {
	Stream   string     `json:"stream"`
	Sequence int64      `json:"sequence"`
	Items    []flowItem `json:"items"`
	// Telemetry 是 agent 上报的 elyrax 连接级遥测(掉包窗口/逐跳
	// 状态),按 route 归到对应隧道,面板实时展示。
	Telemetry []flowUploadTelemetry `json:"telemetry,omitempty"`
}

// flowUploadTelemetry 是遥测条目(agent 侧 elyrax.TelemetryItem 的
// 镜像)。
type flowUploadTelemetry struct {
	Route string `json:"route"`
	Kind  string `json:"kind"` // drop-window | hop-status
	Msg   string `json:"msg"`
	Time  int64  `json:"time"`
	// hop-status 结构化字段:
	Hop  int    `json:"hop"`
	CID  uint32 `json:"cid"`
	Sent uint64 `json:"sent"`
	Recv uint64 `json:"recv"`
	RTT  uint64 `json:"rtt"`
	// OriginAddr 是状态来源机器的地址(面板归因到具体机器)。
	OriginAddr string `json:"originAddr"`
}

var errInvalidTraffic = errors.New("invalid traffic upload")

func (h *Handler) serveFlowUpload(w http.ResponseWriter, r *http.Request, reliable bool) {
	if r.Method != http.MethodPost {
		http.Error(w, "POST required", http.StatusMethodNotAllowed)
		return
	}
	secret := flowSecretFromRequest(r)
	node, err := h.repo.GetNodeBySecret(secret)
	if err != nil {
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	if node == nil {
		http.Error(w, "invalid node", http.StatusUnauthorized)
		return
	}
	// 修复(ELYRA-013):限制流量上报请求体,防止无界 io.ReadAll。
	r.Body = http.MaxBytesReader(w, r.Body, maxFlowBodyBytes)
	raw, err := readAndDecryptFlowBody(r.Body, secret)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		http.Error(w, "invalid traffic body", http.StatusBadRequest)
		return
	}
	var envelope flowUploadEnvelope
	if reliable {
		err = json.Unmarshal([]byte(raw), &envelope)
		decoded, decodeErr := hex.DecodeString(envelope.Stream)
		if decodeErr != nil || len(decoded) != 16 || envelope.Sequence <= 0 {
			err = errInvalidTraffic
		}
	} else {
		err = json.Unmarshal([]byte(raw), &envelope.Items)
	}
	if err != nil {
		http.Error(w, "invalid traffic upload", http.StatusBadRequest)
		return
	}
	reject := func(status int, reason string) {
		if !reliable {
			http.Error(w, "invalid traffic upload", status)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(map[string]any{"stream": envelope.Stream, "sequence": envelope.Sequence, "error": reason})
	}
	if validateFlowUploadItems(envelope.Items) != nil {
		reject(http.StatusBadRequest, "invalid_batch")
		return
	}
	now := time.Now()
	var batch flowUploadBatch
	apply := func(tx *repo.Repository) error {
		local := &Handler{repo: tx}
		metas, err := tx.GetFlowUploadForwardMetas(collectFlowUploadForwardIDs(envelope.Items))
		if err != nil {
			return err
		}
		batch = local.buildNodeFlowUploadBatch(node.ID, envelope.Items, metas)
		if err := local.commitFlowUploadBatch(node.ID, &batch, now); err != nil {
			return err
		}
		local.ingestTunnelTelemetry(node.ID, envelope.Telemetry)
		return local.recordTunnelMetricsFromForwardBatch(node.ID, batch.forwardTraffic, metas, now.UnixMilli())
	}
	applied := true
	if reliable {
		data, _ := json.Marshal(envelope.Items)
		applied, err = h.repo.ApplyTrafficBatch(fmt.Sprintf("flow:%d:%s", node.ID, envelope.Stream), envelope.Sequence, fmt.Sprintf("%x", sha256.Sum256(data)), apply)
	} else {
		err = h.repo.Transaction(apply)
	}
	if err != nil {
		log.Printf("flow upload failed node_id=%d err=%v", node.ID, err)
		var gap *repo.TrafficSequenceGap
		switch {
		case errors.As(err, &gap):
			reject(http.StatusConflict, "reset_stream")
		case errors.Is(err, repo.ErrTrafficSequence):
			reject(http.StatusConflict, "identity_conflict")
		case errors.Is(err, errInvalidTraffic):
			reject(http.StatusBadRequest, "invalid_batch")
		default:
			http.Error(w, "traffic upload not committed", http.StatusServiceUnavailable)
		}
		return
	}
	if reliable {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(struct {
			Stream   string `json:"stream"`
			Sequence int64  `json:"sequence"`
		}{envelope.Stream, envelope.Sequence})
	} else {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
	}
	// Commit acknowledgement must not wait for a slow/offline node control RPC.
	if flusher, ok := w.(http.Flusher); ok {
		flusher.Flush()
	}
	if applied {
		h.enforceFlowUploadBatch(node.ID, batch)
	}
}

// === 自 handler.go 拆分(ELYRA-005 步骤1) ===

type flowItem struct {
	N string `json:"n"`
	U int64  `json:"u"`
	D int64  `json:"d"`
}

func (h *Handler) flowTest(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("test"))
}

func (h *Handler) flowConfig(w http.ResponseWriter, r *http.Request) {
	secret := flowSecretFromRequest(r)
	node, err := h.repo.GetNodeBySecret(secret)
	if err != nil || node == nil {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok"))
		return
	}

	// 修复(ELYRA-013):限制流量上报请求体,防止无界 io.ReadAll。
	r.Body = http.MaxBytesReader(w, r.Body, maxFlowBodyBytes)
	rawData, err := readAndDecryptFlowBody(r.Body, secret)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		// 修复(CROSS-012):解密失败不再静默回 "ok",否则 agent 无法感知
		// 孤儿清理失效(agent 侧对非 ok 响应会记录并回退重试)。
		http.Error(w, "decrypt_failed", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(rawData) != "" {
		h.cleanNodeConfigs(node.ID, rawData)
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
}

func (h *Handler) flowUpload(w http.ResponseWriter, r *http.Request) {
	h.serveFlowUpload(w, r, false)
}

// flowCryptoCache caches AES crypto instances by secret to avoid per-request SHA256+GCM init.
var flowCryptoCache sync.Map

func getOrCreateFlowCrypto(secret string) *security.AESCrypto {
	if v, ok := flowCryptoCache.Load(secret); ok {
		return v.(*security.AESCrypto)
	}
	c, err := security.NewAESCrypto(secret)
	if err != nil {
		return nil
	}
	flowCryptoCache.Store(secret, c)
	return c
}

// maxFlowBodyBytes 是 /flow/upload 与 /flow/config 请求体的上限
// (ELYRA-013):正常批上报远小于该值,防止无界 io.ReadAll 被滥用。

// maxFlowBodyBytes 是 /flow/upload 与 /flow/config 请求体的上限
// (ELYRA-013):正常批上报远小于该值,防止无界 io.ReadAll 被滥用。
const maxFlowBodyBytes = 10 << 20

// flowSecretFromRequest 修复(CROSS-006):secret 优先从 X-Elyra-Secret 头
// 读取(与 WS 通道一致的 Header 化),URL query 保留为旧 agent 兼容兜底,
// 避免凭据长期出现在访问日志/代理日志中。

// flowSecretFromRequest 修复(CROSS-006):secret 优先从 X-Elyra-Secret 头
// 读取(与 WS 通道一致的 Header 化),URL query 保留为旧 agent 兼容兜底,
// 避免凭据长期出现在访问日志/代理日志中。
func flowSecretFromRequest(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get("X-Elyra-Secret")); v != "" {
		return v
	}
	return strings.TrimSpace(r.URL.Query().Get("secret"))
}

func readAndDecryptFlowBody(body io.ReadCloser, secret string) (string, error) {
	defer body.Close()
	raw, err := io.ReadAll(body)
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return "", nil
	}

	var wrap struct {
		Encrypted bool   `json:"encrypted"`
		Data      string `json:"data"`
		Timestamp int64  `json:"timestamp"`
	}
	if err := json.Unmarshal(raw, &wrap); err != nil || !wrap.Encrypted || strings.TrimSpace(wrap.Data) == "" {
		return text, nil
	}

	crypto := getOrCreateFlowCrypto(secret)
	if crypto == nil {
		return text, nil
	}
	plain, err := crypto.Decrypt(wrap.Data)
	if err != nil {
		return "", fmt.Errorf("decrypt flow body: %w", err)
	}
	return string(plain), nil
}
