package contract_test

import (
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-backend/internal/http/handler"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

// TestFlowUploadV2Receiver guards ELYRA-015: /flow/upload/v2 (the primary
// traffic channel) previously had zero tests. Covers: valid commit, replay
// idempotency, malformed stream rejection and sequence-gap reset.
func TestFlowUploadV2Receiver(t *testing.T) {
	r, err := repo.Open(t.TempDir() + "/flowv2.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	h := handler.New(r, "unit-test-secret")
	if err := r.DB().Create(&model.Node{ID: 1, Name: "n1", Secret: "flowv2-secret", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.DB().Create(&model.Tunnel{ID: 9, Name: "t9", TrafficRatio: 1, Flow: 1, Type: 1, Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.DB().Create(&model.Forward{ID: 70, UserID: 2, UserName: "u2", Name: "f70", TunnelID: 9, RemoteAddr: "127.0.0.1:80", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	// 所有权:节点 1 必须拥有该转发(forward_port 行)。
	if err := r.DB().Create(&model.ForwardPort{ForwardID: 70, NodeID: 1, Port: 31080}).Error; err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	h.Register(mux)

	stream := hex.EncodeToString([]byte("0123456789abcdef")) // 16 bytes
	post := func(seq int64, items []map[string]interface{}) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]interface{}{
			"stream": stream, "sequence": seq,
			"items": items,
		})
		req := httptest.NewRequest(http.MethodPost, "/flow/upload/v2?secret=flowv2-secret", strings.NewReader(string(body)))
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res
	}

	items := []map[string]interface{}{{"n": "70_2_0_tcp", "u": 100, "d": 50}}
	res := post(1, items)
	if res.Code != http.StatusOK {
		t.Fatalf("valid upload = %d body=%s", res.Code, res.Body.String())
	}
	var fw model.Forward
	// u=上传(用户出)归 out_flow,d=下载归 in_flow。
	if err := r.DB().First(&fw, 70).Error; err != nil || fw.InFlow != 50 || fw.OutFlow != 100 {
		t.Fatalf("forward counters = %+v err=%v", fw, err)
	}

	// 同序列重放:幂等,计数不变。
	res = post(1, items)
	if res.Code != http.StatusOK {
		t.Fatalf("replay = %d", res.Code)
	}
	if err := r.DB().First(&fw, 70).Error; err != nil || fw.InFlow != 50 {
		t.Fatalf("replay must not double-apply: %+v", fw)
	}

	// 序列跳变:要求重置流。
	res = post(99, items)
	if res.Code != http.StatusConflict || !strings.Contains(res.Body.String(), "reset_stream") {
		t.Fatalf("gap = %d body=%s", res.Code, res.Body.String())
	}

	// 非法 stream(非 16 字节):bad request。
	badBody, _ := json.Marshal(map[string]interface{}{"stream": "zz", "sequence": 1, "items": items})
	req := httptest.NewRequest(http.MethodPost, "/flow/upload/v2?secret=flowv2-secret", strings.NewReader(string(badBody)))
	res = httptest.NewRecorder()
	mux.ServeHTTP(res, req)
	if res.Code != http.StatusBadRequest {
		t.Fatalf("malformed stream = %d", res.Code)
	}
}

// TestFlowSecretHeaderFirst guards CROSS-006: /flow endpoints accept the
// secret from X-Elyra-Secret (no query param), while the query form keeps
// working for old agents.
func TestFlowSecretHeaderFirst(t *testing.T) {
	r, err := repo.Open(t.TempDir() + "/flowheader.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	h := handler.New(r, "unit-test-secret")
	if err := r.DB().Create(&model.Node{ID: 1, Name: "n1", Secret: "header-secret", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	h.Register(mux)

	post := func(target, secretHeader, query string) int {
		req := httptest.NewRequest(http.MethodPost, target+query, strings.NewReader(`{}`))
		if secretHeader != "" {
			req.Header.Set("X-Elyra-Secret", secretHeader)
		}
		res := httptest.NewRecorder()
		mux.ServeHTTP(res, req)
		return res.Code
	}
	// 头认证(无 query secret):节点存在,解密失败回 400 而非 401 级别的不存在——
	// 状态码 400=已过节点鉴权;仅头认证应到达相同路径。
	codeHeader := post("/flow/config", "header-secret", "")
	codeQuery := post("/flow/config", "", "?secret=header-secret")
	if codeHeader != codeQuery {
		t.Fatalf("header-auth path %d != query path %d", codeHeader, codeQuery)
	}
}
