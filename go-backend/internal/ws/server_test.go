package ws

import (
	"encoding/json"
	"go-backend/internal/security"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"go-backend/internal/auth"
	"go-backend/internal/store/repo"

	"github.com/gorilla/websocket"
)

func TestServeHTTPRejectsDisabledAdminToken(t *testing.T) {
	secret := "unit-test-secret"
	token, err := auth.GenerateTokenAt(1, "admin_user", 0, secret, time.Now())
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	server := NewServer(nil, secret)
	server.SetUserAuthStateLookup(func(userID int64) (*auth.UserAuthState, error) {
		return &auth.UserAuthState{ID: userID, RoleID: 0, Status: 0, PasswordChangedAt: 0}, nil
	})

	req := httptest.NewRequest(http.MethodGet, "/system-info?type=0&secret="+url.QueryEscape(token), nil)
	rec := httptest.NewRecorder()

	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected forbidden for disabled admin token, got %d", rec.Code)
	}
}

func TestServeHTTPRejectsNonAdminToken(t *testing.T) {
	secret := "unit-test-secret"
	token, err := auth.GenerateTokenAt(2, "normal_user", 1, secret, time.Now())
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	server := NewServer(nil, secret)
	server.SetUserAuthStateLookup(func(userID int64) (*auth.UserAuthState, error) {
		return &auth.UserAuthState{ID: userID, RoleID: 1, Status: 1, PasswordChangedAt: 0}, nil
	})

	req := httptest.NewRequest(http.MethodGet, "/system-info?type=0&secret="+url.QueryEscape(token), nil)
	rec := httptest.NewRecorder()

	server.ServeHTTP(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected forbidden for non-admin token, got %d", rec.Code)
	}
}

func TestValidateAdminSessionRejectsAuthStateChanges(t *testing.T) {
	secret := "unit-test-secret"
	token, err := auth.GenerateTokenAt(1, "admin_user", 0, secret, time.Now())
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	claims, err := auth.ParseClaims(token, secret)
	if err != nil {
		t.Fatalf("parse claims: %v", err)
	}

	tests := []struct {
		name  string
		state *auth.UserAuthState
	}{
		{name: "disabled", state: &auth.UserAuthState{ID: 1, RoleID: 0, Status: 0, PasswordChangedAt: 0}},
		{name: "role changed", state: &auth.UserAuthState{ID: 1, RoleID: 1, Status: 1, PasswordChangedAt: 0}},
		{name: "password changed", state: &auth.UserAuthState{ID: 1, RoleID: 0, Status: 1, PasswordChangedAt: claims.IatMs + 1}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := NewServer(nil, secret)
			server.SetUserAuthStateLookup(func(userID int64) (*auth.UserAuthState, error) {
				return tt.state, nil
			})

			if ok := server.validateAdminSession(1, claims); ok {
				t.Fatalf("expected session validation to fail for %s state", tt.name)
			}
		})
	}
}

func TestValidateAdminSessionRejectsExpiredToken(t *testing.T) {
	secret := "unit-test-secret"
	token, err := auth.GenerateTokenAt(1, "admin_user", 0, secret, time.Now())
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}
	claims, err := auth.ParseClaims(token, secret)
	if err != nil {
		t.Fatalf("parse claims: %v", err)
	}
	claims.Exp = 1

	server := NewServer(nil, secret)
	server.SetUserAuthStateLookup(func(userID int64) (*auth.UserAuthState, error) {
		return &auth.UserAuthState{ID: userID, RoleID: 0, Status: 1, PasswordChangedAt: 0}, nil
	})

	if ok := server.validateAdminSession(1, claims); ok {
		t.Fatal("expected expired token to be rejected")
	}
}

func TestConnWrapSerializesConcurrentWrites(t *testing.T) {
	serverConn, clientConn := websocketTestPipe(t)
	defer serverConn.Close()
	defer clientConn.Close()

	cw := &connWrap{conn: serverConn}
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		for i := 0; i < 64; i++ {
			if _, _, err := clientConn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	var wg sync.WaitGroup
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := writeWSMessage(cw, websocket.TextMessage, []byte("x")); err != nil {
				t.Errorf("writeWSMessage() error = %v", err)
			}
		}()
	}

	wg.Wait()
	_ = clientConn.Close()
	<-readerDone
}

func websocketTestPipe(t *testing.T) (*websocket.Conn, *websocket.Conn) {
	t.Helper()

	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	serverConnCh := make(chan *websocket.Conn, 1)
	serverErrCh := make(chan error, 1)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			serverErrCh <- err
			return
		}
		serverConnCh <- conn
	}))
	t.Cleanup(ts.Close)

	clientConn, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(ts.URL, "http"), nil)
	if err != nil {
		t.Fatalf("dial websocket: %v", err)
	}

	select {
	case err := <-serverErrCh:
		t.Fatalf("upgrade websocket: %v", err)
	case serverConn := <-serverConnCh:
		return serverConn, clientConn
	}

	return nil, nil
}

func TestTCPPingCommandCarriesQueueAndExecutionBudget(t *testing.T) {
	serverConn, agentConn := websocketTestPipe(t)
	defer serverConn.Close()
	defer agentConn.Close()
	server := NewServer(nil, "test-secret")
	server.nodes[7] = &nodeSession{nodeID: 7, conn: &connWrap{conn: serverConn}}
	done := make(chan error, 1)
	go func() {
		_, err := server.SendCommand(7, "TcpPing", map[string]interface{}{"ip": "127.0.0.1"}, 2*time.Second)
		done <- err
	}()
	agentConn.SetReadDeadline(time.Now().Add(time.Second))
	var command struct {
		Type      string `json:"type"`
		RequestID string `json:"requestId"`
		TimeoutMS int64  `json:"timeoutMs"`
	}
	if err := agentConn.ReadJSON(&command); err != nil {
		t.Fatal(err)
	}
	if command.Type != "TcpPing" || command.TimeoutMS != 2000 || command.RequestID == "" {
		t.Fatalf("unexpected command budget: %+v", command)
	}
	response, err := json.Marshal(commandResponse{Type: "TcpPingResponse", Success: true, RequestID: command.RequestID})
	if err != nil {
		t.Fatal(err)
	}
	server.tryResolvePending(7, string(response))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestRealtimeSessionGetsLatestNodeMetricOnConnect(t *testing.T) {
	secret := "unit-test-secret"
	token, err := auth.GenerateTokenAt(1, "admin_user", 0, secret, time.Now())
	if err != nil {
		t.Fatalf("generate token: %v", err)
	}

	r, err := repo.Open(t.TempDir() + "/metric.db")
	if err != nil {
		t.Fatalf("open repo: %v", err)
	}
	defer r.Close()
	now := time.Now().UnixMilli()
	if err := r.DB().Exec(`
		INSERT INTO node(name, secret, server_ip, port, created_time, updated_time, status, tcp_listen_addr, udp_listen_addr, inx)
		VALUES('metric-node', 'metric-node-secret', '10.9.0.1', '40000-40010', ?, ?, 0, '[::]', '[::]', 0)
	`, now, now).Error; err != nil {
		t.Fatalf("insert node: %v", err)
	}

	server := NewServer(r, secret)
	server.SetUserAuthStateLookup(func(userID int64) (*auth.UserAuthState, error) {
		return &auth.UserAuthState{ID: userID, RoleID: 0, Status: 1, PasswordChangedAt: 0}, nil
	})
	ts := httptest.NewServer(server)
	defer ts.Close()
	wsURL := "ws" + strings.TrimPrefix(ts.URL, "http") + "/system-info"

	dialAdmin := func() *websocket.Conn {
		t.Helper()
		conn, _, err := websocket.DefaultDialer.Dial(wsURL+"?type=0&secret="+url.QueryEscape(token), nil)
		if err != nil {
			t.Fatalf("dial admin websocket: %v", err)
		}
		return conn
	}
	waitLastMetric := func(want int) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for {
			server.mu.RLock()
			got := len(server.lastMetric)
			server.mu.RUnlock()
			if got == want {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("cached metrics = %d, want %d", got, want)
			}
			time.Sleep(10 * time.Millisecond)
		}
	}

	node, _, err := websocket.DefaultDialer.Dial(wsURL+"?type=1&secret=metric-node-secret&version=v1", nil)
	if err != nil {
		t.Fatalf("dial node websocket: %v", err)
	}
	if err := node.WriteMessage(websocket.TextMessage, []byte(`{"type":"metric","data":{"cpu_usage":12.5}}`)); err != nil {
		t.Fatalf("send metric: %v", err)
	}
	waitLastMetric(1)

	admin := dialAdmin()
	_ = admin.SetReadDeadline(time.Now().Add(2 * time.Second))
	_, raw, err := admin.ReadMessage()
	_ = admin.Close()
	if err != nil {
		t.Fatalf("expected the cached metric on connect: %v", err)
	}
	if msg := string(raw); !strings.Contains(msg, `"type":"metric"`) || !strings.Contains(msg, "cpu_usage") {
		t.Fatalf("unexpected first message: %s", msg)
	}

	// Once the node disconnects its metric is stale and must not be replayed.
	_ = node.Close()
	waitLastMetric(0)
	admin = dialAdmin()
	defer admin.Close()
	// The node-offline status broadcast can reach the new session; only a
	// replayed metric is wrong.
	_ = admin.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	for {
		_, raw, err := admin.ReadMessage()
		if err != nil {
			break
		}
		if strings.Contains(string(raw), `"type":"metric"`) {
			t.Fatalf("expected no metric replay after the node went offline, got %s", raw)
		}
	}
}

// TestCheckOriginConfigGated guards ELYRA-007: with cors_origins configured,
// handshakes must come from the same host or the allowlist; without config
// (historical default) and for headerless clients everything stays allowed.
func TestCheckOriginConfigGated(t *testing.T) {
	r, err := repo.Open(filepath.Join(t.TempDir(), "origin.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	server := NewServer(r, "test-jwt-secret")

	req := func(origin, host string) *http.Request {
		q := httptest.NewRequest("GET", "http://"+host+"/system-info", nil)
		q.Header.Set("Origin", origin)
		return q
	}

	// 未配置:全放行(历史行为)。
	if !server.upgrader.CheckOrigin(req("https://evil.example.net", "panel.local")) {
		t.Fatal("default (no config) must allow all origins")
	}

	if err := r.UpsertConfig("cors_origins", "https://panel.example.com", time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if !server.upgrader.CheckOrigin(req("https://panel.example.com", "panel.local")) {
		t.Fatal("whitelisted origin must pass")
	}
	if !server.upgrader.CheckOrigin(req("https://panel.local", "panel.local")) {
		t.Fatal("same-host origin must pass")
	}
	if server.upgrader.CheckOrigin(req("https://evil.example.net", "panel.local")) {
		t.Fatal("disallowed origin must be rejected")
	}
	noOrigin := httptest.NewRequest("GET", "http://panel.local/system-info", nil)
	if !server.upgrader.CheckOrigin(noOrigin) {
		t.Fatal("headerless clients (agents/CLI) must stay allowed")
	}
}

// TestDecryptIfNeeded guards the panel half of CROSS-009: encrypted
// envelopes decrypt with the right secret, plain payloads pass through, and
// wrong-key ciphertext falls back to the raw text instead of erroring.
func TestDecryptIfNeeded(t *testing.T) {
	crypto, err := security.NewAESCrypto("panel-side-secret")
	if err != nil {
		t.Fatal(err)
	}
	encrypted, err := crypto.Encrypt([]byte(`{"type":"DeleteServiceResponse","requestId":"r1"}`))
	if err != nil {
		t.Fatal(err)
	}
	wrap, err := json.Marshal(map[string]interface{}{"encrypted": true, "data": encrypted})
	if err != nil {
		t.Fatal(err)
	}
	if got := decryptIfNeeded(wrap, crypto, "panel-side-secret"); !strings.Contains(got, `"requestId":"r1"`) {
		t.Fatalf("decryptIfNeeded = %q", got)
	}
	if got := decryptIfNeeded([]byte(`{"type":"PlainResponse","requestId":"r2"}`), crypto, "panel-side-secret"); !strings.Contains(got, "PlainResponse") {
		t.Fatalf("plain passthrough = %q", got)
	}
	other, err := security.NewAESCrypto("other-secret")
	if err != nil {
		t.Fatal(err)
	}
	bad, _ := other.Encrypt([]byte(`{"type":"X"}`))
	badWrap, _ := json.Marshal(map[string]interface{}{"encrypted": true, "data": bad})
	if got := decryptIfNeeded(badWrap, crypto, "panel-side-secret"); !strings.Contains(got, `"encrypted"`) {
		t.Fatalf("wrong-key ciphertext must fall back to raw text, got %q", got)
	}
}

// TestNodeSecretFromRequestGuards ELYRA-021: the legacy X-Flyx-* headers
// still authenticate, so a panel-first upgrade no longer locks pre-5.7.0
// agents out with permanent 403.
func TestNodeSecretFromRequest(t *testing.T) {
	req := httptest.NewRequest("GET", "http://panel.local/system-info?type=1", nil)
	req.Header.Set("X-Flyx-Secret", "legacy-secret")
	if got := nodeSecretFromRequest(req); got != "legacy-secret" {
		t.Fatalf("legacy secret header = %q", got)
	}
	req2 := httptest.NewRequest("GET", "http://panel.local/system-info?type=1&secret=query-secret", nil)
	if got := nodeSecretFromRequest(req2); got != "query-secret" {
		t.Fatalf("query secret = %q", got)
	}
	req3 := httptest.NewRequest("GET", "http://panel.local/system-info?type=1", nil)
	req3.Header.Set("X-Elyra-Secret", "new-secret")
	req3.Header.Set("X-Flyx-Secret", "legacy-secret")
	if got := nodeSecretFromRequest(req3); got != "new-secret" {
		t.Fatalf("new header must win: %q", got)
	}
	req4 := httptest.NewRequest("GET", "http://panel.local/system-info?type=1", nil)
	req4.Header.Set("X-Flyx-Bootstrap", "legacy-token")
	if got := nodeBootstrapFromRequest(req4); got != "legacy-token" {
		t.Fatalf("legacy bootstrap header = %q", got)
	}
}

// TestAdminOutboxDropsOldest guards ELYRA-009: the admin broadcast queue is
// bounded and drops the oldest message on overflow, so a slow consumer can
// never block the broadcast loop.
func TestAdminOutboxDropsOldest(t *testing.T) {
	cw := &connWrap{outbox: make(chan []byte, 2)}
	cw.enqueueAdminMessage([]byte("m1"))
	cw.enqueueAdminMessage([]byte("m2"))
	cw.enqueueAdminMessage([]byte("m3")) // 溢出:丢 m1
	first := string(<-cw.outbox)
	second := string(<-cw.outbox)
	if first != "m2" || second != "m3" {
		t.Fatalf("outbox = %q,%q want m2,m3", first, second)
	}
	select {
	case extra := <-cw.outbox:
		t.Fatalf("unexpected extra message %q", extra)
	default:
	}
}

// TestAdminEnqueueNeverBlocksOnSocket guards ELYRA-009 (量化):广播投递
// 只做入队/丢最旧,不触碰 socket——即使无写协程消费,10k 次投递也在
// 毫秒级完成(旧实现每次广播对慢连接可阻塞至多 5s 写超时)。
func TestAdminEnqueueNeverBlocksOnSocket(t *testing.T) {
	cw := &connWrap{outbox: make(chan []byte, 2)} // 无 startAdminOutbox:满队列
	start := time.Now()
	const n = 10000
	for i := 0; i < n; i++ {
		cw.enqueueAdminMessage([]byte("xxxxxxxx"))
	}
	elapsed := time.Since(start)
	t.Logf("%d enqueues with saturated outbox: %s", n, elapsed.Round(time.Microsecond))
	if elapsed > 100*time.Millisecond {
		t.Fatalf("enqueue path too slow: %s", elapsed)
	}
}
