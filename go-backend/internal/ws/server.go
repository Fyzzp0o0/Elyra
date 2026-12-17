package ws

import (
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"go-backend/internal/auth"
	"go-backend/internal/security"
	"go-backend/internal/store/repo"
)

type encryptedMessage struct {
	Encrypted bool   `json:"encrypted"`
	Data      string `json:"data"`
	Timestamp int64  `json:"timestamp"`
}

type broadcastMessage struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
	Data string `json:"data"`
}

type connWrap struct {
	conn *websocket.Conn
	mu   sync.Mutex
	// outbox 修复(ELYRA-009):管理员实时广播经有界队列+专用写协程,
	// 慢消费者不再阻塞广播循环(满则丢最旧,保留最新状态)。
	outbox     chan []byte
	outboxOnce sync.Once
}

type nodeSession struct {
	nodeID int64
	secret string
	conn   *connWrap
	crypto *security.AESCrypto // 缓存的 AES 加密器，避免每条消息重建
	via    int                 // 0=主控地址,>0=第 via 个备用地址
}

type adminSession struct {
	userID int64
	claims auth.Claims
	conn   *connWrap
}

type commandResponse struct {
	Type      string          `json:"type"`
	Success   bool            `json:"success"`
	Message   string          `json:"message"`
	Data      json.RawMessage `json:"data,omitempty"`
	RequestID string          `json:"requestId,omitempty"`
	ErrorCode string          `json:"errorCode,omitempty"`
}

type pendingRequest struct {
	nodeID int64
	ch     chan CommandResult
	// cmdType/data 供断链重放(ELYRA-018)。
	cmdType string
	data    interface{}
}

const (
	// CROSS-016:与 Agent 保活参数(20s ping/60s read-wait)不对称但兼容:
	// 45s > 20s、60s > 15s,双端均无假超时,维持现状并互指注释。
	wsPingPeriod = 15 * time.Second
	wsPongWait   = 45 * time.Second
	wsWriteWait  = 5 * time.Second
)

type CommandResult struct {
	Type    string                 `json:"type"`
	Success bool                   `json:"success"`
	Message string                 `json:"message"`
	Data    map[string]interface{} `json:"data,omitempty"`
	// ErrorCode 修复(CROSS-008):agent 结构化错误码,判定优先于文案。
	ErrorCode string `json:"errorCode,omitempty"`
}

type Server struct {
	repo                *repo.Repository
	jwtSecret           string
	upgrader            websocket.Upgrader
	onNodeOnline        func(nodeID int64)
	onNodeMetric        func(nodeID int64, info SystemInfo)
	onNodeOffline       func(nodeID int64)
	onNodeVersionUpdate func(nodeID int64, version string)
	getUserAuthState    func(userID int64) (*auth.UserAuthState, error)

	mu           sync.RWMutex
	replayQueues map[int64][]replayCommand
	admins       map[*adminSession]struct{}
	nodes        map[int64]*nodeSession
	byConn       map[*websocket.Conn]*nodeSession
	pending      map[string]pendingRequest
	// lastMetric holds each online node's latest broadcast metric message, so
	// a page that connects between agent reports shows metrics right away
	// instead of waiting for the next report.
	lastMetric map[int64]string
	// fallbackSince records when each online node switched to a backup
	// master address (via > 0); cleared when it reconnects to the primary.
	fallbackSince map[int64]int64
}

type SystemInfo struct {
	Uptime           uint64  `json:"uptime"`
	BytesReceived    uint64  `json:"bytes_received"`
	BytesTransmitted uint64  `json:"bytes_transmitted"`
	CPUUsage         float64 `json:"cpu_usage"`
	MemoryUsage      float64 `json:"memory_usage"`
	DiskUsage        float64 `json:"disk_usage"`
	Load1            float64 `json:"load1"`
	Load5            float64 `json:"load5"`
	Load15           float64 `json:"load15"`
	TCPConns         int64   `json:"tcp_conns"`
	UDPConns         int64   `json:"udp_conns"`
	NetInSpeed       int64   `json:"net_in_speed"`
	NetOutSpeed      int64   `json:"net_out_speed"`
	// Reported by agents from this release on; zero from older ones.
	CPUCores  int    `json:"cpu_cores,omitempty"`
	MemUsed   uint64 `json:"mem_used,omitempty"`
	MemTotal  uint64 `json:"mem_total,omitempty"`
	DiskUsed  uint64 `json:"disk_used,omitempty"`
	DiskTotal uint64 `json:"disk_total,omitempty"`
	// Reported by agents from 3.9.0 on.
	SwapUsed     uint64 `json:"swap_used,omitempty"`
	SwapTotal    uint64 `json:"swap_total,omitempty"`
	ProcessCount int64  `json:"process_count,omitempty"`
	// Host comes with a connection's first report and when it changes.
	Host *HostFacts `json:"host,omitempty"`
}

// HostFacts describes the machine an agent runs on.
type HostFacts struct {
	OS             string `json:"os"`
	Kernel         string `json:"kernel"`
	Arch           string `json:"arch"`
	CPUName        string `json:"cpu_name"`
	Virtualization string `json:"virtualization"`
}

func (s *Server) SetNodeOnlineHook(fn func(nodeID int64)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onNodeOnline = fn
	s.mu.Unlock()
}

func (s *Server) SetNodeOfflineHook(fn func(nodeID int64)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onNodeOffline = fn
	s.mu.Unlock()
}

// SetNodeVersionUpdateHook registers a callback invoked with the version an
// agent reported in its handshake (empty string when omitted). The panel
// uses it to verify in-flight agent upgrades (CROSS-004/T-009).
func (s *Server) SetNodeVersionUpdateHook(fn func(nodeID int64, version string)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onNodeVersionUpdate = fn
	s.mu.Unlock()
}

// IsNodeOnline reports whether the node has a live agent connection.
// NodeSessionSecret returns the secret of the node's current live session,
// or "" when the node has no session.
func (s *Server) NodeSessionSecret(nodeID int64) string {
	if s == nil {
		return ""
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	if ns, ok := s.nodes[nodeID]; ok {
		return ns.secret
	}
	return ""
}

// FallbackInfo reports the node's current connection route: via=0 means the
// primary master address, via>0 means backup address #via, with the switch
// time in Unix milliseconds (0 when on the primary).
func (s *Server) FallbackInfo(nodeID int64) (via int, since int64) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if ns, ok := s.nodes[nodeID]; ok {
		via = ns.via
	}
	since = s.fallbackSince[nodeID]
	return
}

func (s *Server) IsNodeOnline(nodeID int64) bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	_, ok := s.nodes[nodeID]
	return ok
}

func (s *Server) SetNodeMetricHook(fn func(nodeID int64, info SystemInfo)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.onNodeMetric = fn
	s.mu.Unlock()
}

func NewServer(repo *repo.Repository, jwtSecret string) *Server {
	return &Server{
		repo:      repo,
		jwtSecret: jwtSecret,
		upgrader: websocket.Upgrader{
			// 修复(ELYRA-007):配置 cors_origins 白名单时按 Origin 校验,
			// 未配置保持历史全放行(兼容旧客户端)。
			CheckOrigin: func(r *http.Request) bool {
				if repo == nil {
					return true
				}
				cfg, err := repo.GetConfigByName("cors_origins")
				if err != nil || cfg == nil {
					return true
				}
				origin := strings.TrimSpace(r.Header.Get("Origin"))
				host := r.Host
				if origin == "" {
					// 无 Origin 头的非浏览器客户端(agent/CLI)不受 CORS 约束。
					return true
				}
				u, err := url.Parse(origin)
				if err != nil {
					return false
				}
				if strings.EqualFold(u.Host, host) {
					return true
				}
				for _, entry := range strings.Split(cfg.Value, ",") {
					if entry = strings.TrimSpace(entry); entry != "" && entry == origin {
						return true
					}
				}
				return false
			},
		},
		admins:        make(map[*adminSession]struct{}),
		nodes:         make(map[int64]*nodeSession),
		byConn:        make(map[*websocket.Conn]*nodeSession),
		pending:       make(map[string]pendingRequest),
		lastMetric:    make(map[int64]string),
		fallbackSince: make(map[int64]int64),
	}
}

func (s *Server) SetUserAuthStateLookup(fn func(userID int64) (*auth.UserAuthState, error)) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.getUserAuthState = fn
	s.mu.Unlock()
}

// nodeSecretHeader is the WebSocket handshake header carrying the node
// secret (preferred). The query parameter form is kept for agents older
// than 1.1.0. The response header of the same name carries a rotated
// secret back to the agent during bootstrap registration.
const nodeSecretHeader = "X-Elyra-Secret"

// nodeBootstrapHeader carries the one-time bootstrap token for first
// registration (agent 1.2.0+).
const nodeBootstrapHeader = "X-Elyra-Bootstrap"

// 修复(ELYRA-021):品牌迁移(5.7.0 前)Agent 使用的旧协议头。面板先升级时
// 旧 agent 若只带旧头,没有回退会永久 403——保留旧头回退打破升级顺序依赖。
const (
	legacyNodeSecretHeader    = "X-Flyx-Secret"
	legacyNodeBootstrapHeader = "X-Flyx-Bootstrap"
)

func nodeSecretFromRequest(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get(nodeSecretHeader)); v != "" {
		return v
	}
	if v := strings.TrimSpace(r.Header.Get(legacyNodeSecretHeader)); v != "" {
		return v
	}
	// 兼容旧版 Agent(1.0.0 及更早):secret 在查询参数中。
	return strings.TrimSpace(r.URL.Query().Get("secret"))
}

func nodeBootstrapFromRequest(r *http.Request) string {
	if v := strings.TrimSpace(r.Header.Get(nodeBootstrapHeader)); v != "" {
		return v
	}
	return strings.TrimSpace(r.Header.Get(legacyNodeBootstrapHeader))
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	typeVal := query.Get("type")
	secret := nodeSecretFromRequest(r)
	bootstrap := nodeBootstrapFromRequest(r)

	if typeVal == "1" {
		// 一次性引导注册(Agent 1.2.0+):Token 换取长期 Secret。
		// 修复(CROSS-003 方案 A):换密后保留 5 分钟幂等窗口——同 token
		// 重放返回同一 newSecret;窗口内旧 secret 仍可认证;过期后
		// token 视为已消费(403),不再出现"响应丢失→永久失联"。
		if bootstrap != "" {
			node, err := s.repo.GetNodeByBootstrapToken(bootstrap)
			if err != nil || node == nil {
				log.Printf("ws auth failed: bootstrap register token rejected from=%s", r.RemoteAddr)
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			newSecret := randomNodeSecret()
			exchange, err := s.repo.RedeemNodeBootstrapToken(node, bootstrap, newSecret)
			if err != nil {
				log.Printf("ws auth failed: bootstrap redeem rejected from=%s err=%v", r.RemoteAddr, err)
				http.Error(w, "forbidden", http.StatusForbidden)
				return
			}
			if exchange != nil {
				newSecret = exchange.NewSecret
			}
			respHeader := http.Header{nodeSecretHeader: []string{newSecret}}
			s.handleNodeWithHeader(w, r, node.ID, newSecret, respHeader)
			return
		}
		node, err := s.repo.GetNodeBySecret(secret)
		if err != nil || node == nil {
			if err == nil && s.serveUninstalledNode(w, r, secret) {
				return
			}
			log.Printf("ws auth failed: node secret rejected from=%s", r.RemoteAddr)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		s.handleNode(w, r, node.ID, secret)
		return
	}

	if typeVal == "0" {
		claims, ok := auth.ValidateToken(secret, s.jwtSecret)
		if !ok {
			log.Printf("ws auth failed: admin token invalid from=%s", r.RemoteAddr)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		userID, err := strconv.ParseInt(claims.Sub, 10, 64)
		if err != nil {
			log.Printf("ws auth failed: admin token subject invalid from=%s", r.RemoteAddr)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		// Only the admin can log in, so only the admin gets live updates.
		if claims.RoleID != 0 || !s.validateAdminSession(userID, claims) {
			log.Printf("ws auth failed: admin session rejected from=%s user=%d role=%d", r.RemoteAddr, userID, claims.RoleID)
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		s.handleAdmin(w, r, userID, claims)
		return
	}

	http.Error(w, "bad request", http.StatusBadRequest)
}

func (s *Server) handleAdmin(w http.ResponseWriter, r *http.Request, userID int64, claims auth.Claims) {
	conn, err := s.upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	cw := &connWrap{conn: conn}
	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	done := make(chan struct{})
	// 修复(ELYRA-009):管理端广播经有界队列异步投递。
	cw.outbox = make(chan []byte, 64)
	cw.startAdminOutbox(done)
	session := &adminSession{userID: userID, claims: claims, conn: cw}
	go startKeepalive(cw, done, func() bool {
		return s.validateAdminSession(session.userID, session.claims)
	})

	s.registerRealtime(cw, func() { s.admins[session] = struct{}{} })

	defer func() {
		close(done)
		s.mu.Lock()
		delete(s.admins, session)
		s.mu.Unlock()
		_ = conn.Close()
	}()

	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

func (s *Server) handleNode(w http.ResponseWriter, r *http.Request, nodeID int64, secret string) {
	s.handleNodeWithHeader(w, r, nodeID, secret, nil)
}

func (s *Server) handleNodeWithHeader(w http.ResponseWriter, r *http.Request, nodeID int64, secret string, respHeader http.Header) {
	conn, err := s.upgrader.Upgrade(w, r, respHeader)
	if err != nil {
		return
	}
	cw := &connWrap{conn: conn}
	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		return conn.SetReadDeadline(time.Now().Add(wsPongWait))
	})
	done := make(chan struct{})
	go startKeepalive(cw, done, nil)

	version := r.URL.Query().Get("version")
	viaVal := parseIntDefault(r.URL.Query().Get("via"), 0)
	httpVal := parseIntDefault(r.URL.Query().Get("http"), 0)
	tlsVal := parseIntDefault(r.URL.Query().Get("tls"), 0)
	socksVal := parseIntDefault(r.URL.Query().Get("socks"), 0)

	s.mu.Lock()
	if old, ok := s.nodes[nodeID]; ok {
		_ = old.conn.conn.Close()
		delete(s.byConn, old.conn.conn)
	}
	// 初始化 AES 加密器并缓存（仅创建一次）
	var nodeCrypto *security.AESCrypto
	if strings.TrimSpace(secret) != "" {
		nodeCrypto, _ = security.NewAESWireCrypto(secret)
	}
	ns := &nodeSession{nodeID: nodeID, secret: secret, conn: cw, crypto: nodeCrypto, via: viaVal}
	if viaVal > 0 {
		s.fallbackSince[nodeID] = time.Now().UnixMilli()
	} else {
		delete(s.fallbackSince, nodeID)
	}
	s.nodes[nodeID] = ns
	s.byConn[conn] = ns
	s.mu.Unlock()
	// 修复(ELYRA-018):节点重连后,重放此前断链丢失的幂等变异命令。
	go s.replayQueuedCommands(nodeID)

	_ = s.repo.UpdateNodeOnline(nodeID, 1, version, httpVal, tlsVal, socksVal)
	s.mu.RLock()
	versionHook := s.onNodeVersionUpdate
	s.mu.RUnlock()
	if versionHook != nil {
		go versionHook(nodeID, version)
	}
	s.broadcastStatus(nodeID, 1)

	s.mu.RLock()
	onlineHook := s.onNodeOnline
	s.mu.RUnlock()
	if onlineHook != nil {
		go onlineHook(nodeID)
	}

	defer func() {
		close(done)
		needOfflineBroadcast := false
		s.mu.Lock()
		current, ok := s.nodes[nodeID]
		if ok && current.conn != nil && current.conn.conn == conn {
			delete(s.nodes, nodeID)
			needOfflineBroadcast = true
		}
		delete(s.byConn, conn)
		if needOfflineBroadcast {
			delete(s.lastMetric, nodeID)
			delete(s.fallbackSince, nodeID)
		}
		s.mu.Unlock()
		if needOfflineBroadcast {
			s.failPendingForNode(nodeID, "服务器连接已断开")
			_ = s.repo.UpdateNodeStatus(nodeID, 0)
			s.broadcastStatus(nodeID, 0)
			s.mu.RLock()
			offlineHook := s.onNodeOffline
			s.mu.RUnlock()
			if offlineHook != nil {
				go offlineHook(nodeID)
			}
		}
		_ = conn.Close()
	}()

	for {
		_, payload, err := conn.ReadMessage()
		if err != nil {
			return
		}

		msg := decryptIfNeeded(payload, ns.crypto, secret)
		s.tryResolvePending(nodeID, msg)

		var parsed struct {
			Type string `json:"type"`
		}
		if json.Unmarshal([]byte(msg), &parsed) == nil && parsed.Type != "" {
			switch parsed.Type {
			case "metric":
				// Agent 新版指标消息：{type:"metric", data:{...}}
				var envelope struct {
					Data json.RawMessage `json:"data"`
				}
				if err := json.Unmarshal([]byte(msg), &envelope); err == nil && len(envelope.Data) > 0 {
					// 解析 SystemInfo 并调用 hook
					var sysInfo SystemInfo
					if json.Unmarshal(envelope.Data, &sysInfo) == nil {
						s.mu.RLock()
						onMetric := s.onNodeMetric
						s.mu.RUnlock()
						if onMetric != nil {
							go onMetric(nodeID, sysInfo)
						}
					}
					// 广播内层 data 给前端（保持平坦结构兼容性）
					s.broadcastTyped(nodeID, "metric", string(envelope.Data))
				}
				continue
			case "UpgradeProgress":
				s.broadcastTyped(nodeID, "upgrade_progress", msg)
				continue
			default:
				// Unknown typed messages still get broadcast so future
				// agent message types are not silently lost.
				s.broadcastInfo(nodeID, msg)
				continue
			}
		}

		// 兼容旧版 Agent：无 type 字段的系统信息消息
		if looksLikeSystemInfoMessage(msg) {
			var sysInfo SystemInfo
			if err := json.Unmarshal([]byte(msg), &sysInfo); err == nil {
				s.mu.RLock()
				onMetric := s.onNodeMetric
				s.mu.RUnlock()
				if onMetric != nil {
					go onMetric(nodeID, sysInfo)
				}
				s.broadcastTyped(nodeID, "metric", msg)
				continue
			}
		}

		s.broadcastInfo(nodeID, msg)
	}
}

func looksLikeSystemInfoMessage(msg string) bool {
	// Keep this as a cheap heuristic so that arbitrary JSON objects don't get
	// misclassified as metrics (SystemInfo unmarshal would otherwise succeed with
	// all-zero values).
	if strings.TrimSpace(msg) == "" {
		return false
	}
	if !strings.Contains(msg, "{") {
		return false
	}

	keys := []string{
		"\"uptime\"",
		"\"cpu_usage\"",
		"\"memory_usage\"",
		"\"disk_usage\"",
		"\"bytes_received\"",
		"\"bytes_transmitted\"",
		"\"net_in_speed\"",
		"\"net_out_speed\"",
		"\"tcp_conns\"",
		"\"udp_conns\"",
		"\"load1\"",
		"\"load5\"",
		"\"load15\"",
	}
	matched := 0
	for _, k := range keys {
		if strings.Contains(msg, k) {
			matched++
			if matched >= 3 {
				return true
			}
		}
	}
	return false
}

func (s *Server) SendCommand(nodeID int64, cmdType string, data interface{}, timeout time.Duration) (CommandResult, error) {
	if s == nil {
		return CommandResult{}, errors.New("server not initialized")
	}
	if strings.TrimSpace(cmdType) == "" {
		return CommandResult{}, errors.New("command type is empty")
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}

	s.mu.RLock()
	ns, ok := s.nodes[nodeID]
	s.mu.RUnlock()
	if !ok || ns == nil || ns.conn == nil || ns.conn.conn == nil {
		return CommandResult{}, errors.New("服务器不在线")
	}

	requestID := fmt.Sprintf("%d_%d", nodeID, time.Now().UnixNano())
	ch := make(chan CommandResult, 1)

	s.mu.Lock()
	s.pending[requestID] = pendingRequest{nodeID: nodeID, ch: ch, cmdType: cmdType, data: data}
	s.mu.Unlock()

	cleanup := func() {
		s.mu.Lock()
		if p, exists := s.pending[requestID]; exists {
			delete(s.pending, requestID)
			close(p.ch)
		}
		s.mu.Unlock()
	}

	cmdPayload := map[string]interface{}{
		"type":      cmdType,
		"data":      data,
		"requestId": requestID,
	}
	if cmdType == "TcpPing" {
		// The agent counts queueing and execution against the same budget.
		cmdPayload["timeoutMs"] = timeout.Milliseconds()
	}
	rawCmd, err := json.Marshal(cmdPayload)
	if err != nil {
		cleanup()
		return CommandResult{}, err
	}

	messageData := rawCmd
	if ns.crypto != nil {
		encrypted, err := ns.crypto.Encrypt(rawCmd)
		if err != nil {
			cleanup()
			return CommandResult{}, err
		}
		wrapper := map[string]interface{}{
			"encrypted": true,
			"data":      encrypted,
			// 修复(CROSS-018):信封 timestamp 统一为秒(与 Agent 侧一致;
			// 该字段双方均不参与逻辑,仅为排障信息)。
			"timestamp": time.Now().Unix(),
		}
		messageData, err = json.Marshal(wrapper)
		if err != nil {
			cleanup()
			return CommandResult{}, err
		}
	}

	err = writeWSMessage(ns.conn, websocket.TextMessage, messageData)
	if err != nil {
		cleanup()
		return CommandResult{}, err
	}

	select {
	case result, ok := <-ch:
		if !ok {
			return CommandResult{}, errors.New("命令通道已关闭")
		}
		if !result.Success {
			if strings.TrimSpace(result.Message) == "" {
				result.Message = "命令执行失败"
			}
			return result, errors.New(result.Message)
		}
		return result, nil
	case <-time.After(timeout):
		cleanup()
		return CommandResult{}, errors.New("等待服务器响应超时")
	}
}

func (s *Server) tryResolvePending(nodeID int64, message string) {
	if s == nil || strings.TrimSpace(message) == "" {
		return
	}

	// 快速短路：指标消息永远不含 requestId，跳过完整 JSON 解析
	if !strings.Contains(message, "\"requestId\"") {
		return
	}

	var resp commandResponse
	if err := json.Unmarshal([]byte(message), &resp); err != nil {
		return
	}
	if strings.TrimSpace(resp.RequestID) == "" {
		return
	}

	s.mu.Lock()
	p, ok := s.pending[resp.RequestID]
	if ok {
		delete(s.pending, resp.RequestID)
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	if p.nodeID != nodeID {
		select {
		case p.ch <- CommandResult{Type: resp.Type, Success: false, Message: "服务器响应与请求不匹配"}:
		default:
		}
		close(p.ch)
		return
	}

	result := CommandResult{
		Type:      resp.Type,
		Success:   resp.Success,
		Message:   resp.Message,
		ErrorCode: resp.ErrorCode,
	}
	if len(resp.Data) > 0 {
		var data map[string]interface{}
		if err := json.Unmarshal(resp.Data, &data); err == nil {
			result.Data = data
		}
	}

	select {
	case p.ch <- result:
	default:
	}
	close(p.ch)
}

func (s *Server) failPendingForNode(nodeID int64, message string) {
	if s == nil {
		return
	}

	type pair struct {
		id string
		pr pendingRequest
	}
	items := make([]pair, 0)

	s.mu.Lock()
	for id, pr := range s.pending {
		if pr.nodeID != nodeID {
			continue
		}
		items = append(items, pair{id: id, pr: pr})
		delete(s.pending, id)
		// 修复(ELYRA-018):断链丢失的幂等变异命令进入重放队列。
		if isReplayableMutation(pr.cmdType) {
			s.enqueueReplayLocked(nodeID, replayCommand{Type: pr.cmdType, Data: pr.data})
		}
	}
	s.mu.Unlock()

	for _, item := range items {
		select {
		case item.pr.ch <- CommandResult{Success: false, Message: message}:
		default:
		}
		close(item.pr.ch)
	}
}

// replayCommand 是断链后待重放的命令(ELYRA-018)。
type replayCommand struct {
	Type string
	Data interface{}
}

const maxReplayPerNode = 64

// isReplayableMutation 限定可安全重放的幂等变异命令:排除 RotateSecret
// (轮换不幂等)、UpgradeAgent/RollbackAgent(生命周期)与 TuneStart(长任务)。
func isReplayableMutation(cmdType string) bool {
	switch strings.ToLower(strings.TrimSpace(cmdType)) {
	case "addservice", "updateservice", "deleteservice", "pauseservice", "resumeservice",
		"addchains", "updatechains", "deletechains",
		"addlimiters", "updatelimiters", "deletelimiters",
		"addclimiters", "updateclimiters", "deleteclimiters",
		"setprotocol", "tuneapply", "tunecancel":
		return true
	default:
		return false
	}
}

// enqueueReplayLocked 入队(s.mu 已持有):去重(类型+数据哈希),满则丢最旧。
func (s *Server) enqueueReplayLocked(nodeID int64, cmd replayCommand) {
	if s.replayQueues == nil {
		s.replayQueues = make(map[int64][]replayCommand)
	}
	key := replayKey(cmd)
	q := s.replayQueues[nodeID]
	for _, c := range q {
		if replayKey(c) == key {
			return
		}
	}
	if len(q) >= maxReplayPerNode {
		q = q[1:]
	}
	s.replayQueues[nodeID] = append(q, cmd)
}

func replayKey(cmd replayCommand) string {
	raw, err := json.Marshal(cmd.Data)
	if err != nil {
		raw = []byte(fmt.Sprintf("%v", cmd.Data))
	}
	sum := sha256.Sum256(raw)
	return strings.ToLower(cmd.Type) + "_" + hex.EncodeToString(sum[:8])
}

// replayQueuedCommands 在节点重连后顺序重放队列:成功即出队;再次断开
// 则放回队首等待下次重连;其它失败(如校验错误)出队并告警,避免死循环。
func (s *Server) replayQueuedCommands(nodeID int64) {
	for {
		s.mu.Lock()
		q := s.replayQueues[nodeID]
		if len(q) == 0 {
			s.mu.Unlock()
			return
		}
		cmd := q[0]
		s.replayQueues[nodeID] = q[1:]
		s.mu.Unlock()

		if !s.IsNodeOnline(nodeID) {
			s.mu.Lock()
			s.replayQueues[nodeID] = append([]replayCommand{cmd}, s.replayQueues[nodeID]...)
			s.mu.Unlock()
			return
		}
		_, err := s.SendCommand(nodeID, cmd.Type, cmd.Data, 10*time.Second)
		if err == nil {
			continue
		}
		msg := strings.ToLower(err.Error())
		if strings.Contains(msg, "断开") || strings.Contains(msg, "不在线") || strings.Contains(msg, "超时") {
			s.mu.Lock()
			s.replayQueues[nodeID] = append([]replayCommand{cmd}, s.replayQueues[nodeID]...)
			s.mu.Unlock()
			return
		}
		log.Printf("⚠️ replay command dropped type=%s node_id=%d err=%v", cmd.Type, nodeID, err)
	}
}

func (s *Server) broadcastStatus(nodeID int64, status int) {
	payload := map[string]interface{}{
		"id":   strconv.FormatInt(nodeID, 10),
		"type": "status",
		"data": status,
	}
	raw, _ := json.Marshal(payload)
	s.broadcastToRealtime(string(raw))
}

func (s *Server) broadcastInfo(nodeID int64, data string) {
	payload := broadcastMessage{ID: nodeID, Type: "info", Data: data}
	raw, _ := json.Marshal(payload)
	s.broadcastToRealtime(string(raw))
}

func (s *Server) broadcastTyped(nodeID int64, msgType string, data string) {
	payload := broadcastMessage{ID: nodeID, Type: msgType, Data: data}
	raw, _ := json.Marshal(payload)
	if msgType == "metric" {
		s.mu.Lock()
		if _, online := s.nodes[nodeID]; online {
			s.lastMetric[nodeID] = string(raw)
		}
		s.mu.Unlock()
	}
	s.broadcastToRealtime(string(raw))
}

// registerRealtime adds a realtime (admin or monitor) session and sends it the
// latest metric of every online node. The connection's write lock is held
// across both steps, so a broadcast racing with the registration is written
// after the replayed metrics and never gets overwritten by an older one.
func (s *Server) registerRealtime(cw *connWrap, add func()) {
	cw.mu.Lock()
	defer cw.mu.Unlock()

	// 修复(ELYRA-037):注册写入用写锁,快照改用读锁——原实现把 O(N)
	// 拷贝持在写锁内,会阻塞所有广播;cw.mu 全程持有,竞态保证不变。
	s.mu.Lock()
	add()
	s.mu.Unlock()
	s.mu.RLock()
	replay := make([]string, 0, len(s.lastMetric))
	for _, msg := range s.lastMetric {
		replay = append(replay, msg)
	}
	s.mu.RUnlock()

	for _, msg := range replay {
		cw.enqueueAdminMessage([]byte(msg))
	}
}

func (s *Server) broadcastToRealtime(message string) {
	s.mu.RLock()
	admins := make([]*adminSession, 0, len(s.admins))
	for c := range s.admins {
		admins = append(admins, c)
	}
	s.mu.RUnlock()

	for _, c := range admins {
		if c == nil || c.conn == nil || c.conn.conn == nil {
			continue
		}
		// 修复(ELYRA-009):非阻塞投递,慢连接不再串行阻塞广播循环。
		c.conn.enqueueAdminMessage([]byte(message))
	}
}

func decryptIfNeeded(payload []byte, crypto *security.AESCrypto, secret string) string {
	text := string(payload)
	var wrap encryptedMessage
	if err := json.Unmarshal(payload, &wrap); err != nil || !wrap.Encrypted || strings.TrimSpace(wrap.Data) == "" {
		return text
	}

	// 优先使用缓存的 crypto 实例
	c := crypto
	if c == nil && strings.TrimSpace(secret) != "" {
		c, _ = security.NewAESWireCrypto(secret)
	}
	if c == nil {
		return text
	}
	plain, err := c.Decrypt(wrap.Data)
	if err != nil {
		return text
	}
	return string(plain)
}

func parseIntDefault(v string, fallback int) int {
	x, err := strconv.Atoi(v)
	if err != nil {
		return fallback
	}
	return x
}

func (s *Server) validateAdminSession(userID int64, claims auth.Claims) bool {
	if s == nil {
		return false
	}
	if claims.Exp <= time.Now().Unix() {
		return false
	}
	if s.getUserAuthState == nil {
		return true
	}
	state, err := s.getUserAuthState(userID)
	if err != nil || state == nil || state.Status != 1 || state.RoleID != claims.RoleID || claims.IatMs <= state.PasswordChangedAt {
		return false
	}
	if claims.DefaultPasswordPending {
		// The token was issued while the seeded admin still used the default
		// password: no admin WS session until the password is changed.
		return false
	}
	return true
}

func writeWSMessage(cw *connWrap, messageType int, payload []byte) error {
	if cw == nil || cw.conn == nil {
		return errors.New("websocket connection not initialized")
	}
	cw.mu.Lock()
	defer cw.mu.Unlock()

	_ = cw.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
	err := cw.conn.WriteMessage(messageType, payload)
	_ = cw.conn.SetWriteDeadline(time.Time{})
	return err
}

// enqueueAdminMessage 投递管理端广播:队列满时丢最旧(实时状态页语义)。
func (cw *connWrap) enqueueAdminMessage(payload []byte) {
	if cw == nil || cw.outbox == nil {
		return
	}
	msg := append([]byte(nil), payload...)
	for {
		select {
		case cw.outbox <- msg:
			return
		default:
			select {
			case <-cw.outbox:
			default:
				return
			}
		}
	}
}

// startAdminOutbox 启动专用写协程(handleAdmin 调用),done 关闭即退出。
func (cw *connWrap) startAdminOutbox(done <-chan struct{}) {
	if cw == nil || cw.outbox == nil {
		return
	}
	cw.outboxOnce.Do(func() {
		go func() {
			for {
				select {
				case <-done:
					return
				case msg := <-cw.outbox:
					if err := writeWSMessage(cw, websocket.TextMessage, msg); err != nil {
						return
					}
				}
			}
		}()
	})
}

func startKeepalive(cw *connWrap, done <-chan struct{}, validate func() bool) {
	if cw == nil || cw.conn == nil {
		return
	}
	ticker := time.NewTicker(wsPingPeriod)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			return
		case <-ticker.C:
			if validate != nil && !validate() {
				_ = cw.conn.Close()
				return
			}
			err := writeWSMessage(cw, websocket.PingMessage, nil)
			if err != nil {
				_ = cw.conn.Close()
				return
			}
		}
	}
}

// randomNodeSecret returns a fresh 32-hex-char node secret.
func randomNodeSecret() string {
	buf := make([]byte, 16)
	if _, err := crand.Read(buf); err != nil {
		panic(fmt.Sprintf("elyra: entropy source failed: %v", err))
	}
	return hex.EncodeToString(buf)
}
