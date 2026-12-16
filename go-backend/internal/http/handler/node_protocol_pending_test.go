package handler

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"go-backend/internal/http/response"
	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
	"go-backend/internal/ws"
)

// TestOfflineProtocolEditRecordsPending guards CROSS-001: editing
// http/tls/socks while the node is offline no longer fails and drops the
// edit — the DB keeps the new values, a pending marker is recorded, and the
// response carries protocolPending.
func TestOfflineProtocolEditRecordsPending(t *testing.T) {
	r, err := repo.Open(filepath.Join(t.TempDir(), "protocol.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if err := r.DB().Create(&model.Node{ID: 1, Name: "tokyo", Secret: "proto-secret-1", ServerIP: "198.51.100.1", Port: "30000", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	h := &Handler{repo: r, wsServer: ws.NewServer(r, "test-jwt-secret")}

	rec := postJSONToHandler(t, h.nodeUpdate, map[string]interface{}{
		"id": 1, "http": 1, "tls": 1, "socks": 0,
	})
	var out response.R
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Code != 0 {
		t.Fatalf("offline edit must succeed: %+v", out)
	}
	raw, _ := json.Marshal(out.Data)
	var data map[string]interface{}
	_ = json.Unmarshal(raw, &data)
	if data["protocolPending"] != true {
		t.Fatalf("data = %+v, want protocolPending=true", data)
	}
	node, err := r.GetNodeByID(1)
	if err != nil || node == nil || node.HTTP != 1 || node.TLS != 1 || node.Socks != 0 {
		t.Fatalf("node = %+v err=%v, want DB to keep the edited values", node, err)
	}
	if p := h.getPendingNodeProtocol(1); p == nil || p.HTTP != 1 || p.TLS != 1 || p.Socks != 0 {
		t.Fatalf("pending = %+v, want recorded edit", p)
	}
}

// TestOnlineProtocolEditClearsPending ensures a successful online edit does
// not leave a stale pending marker behind.
func TestOnlineProtocolEditClearsPending(t *testing.T) {
	a := newCleanupAgent(t) // node id 1 online, status 1
	h := a.h
	h.setPendingNodeProtocol(1, 1, 1, 1)
	rec := postJSONToHandler(t, h.nodeUpdate, map[string]interface{}{
		"id": 1, "http": 1, "tls": 0, "socks": 0,
	})
	var out response.R
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.Code != 0 {
		t.Fatalf("online edit must succeed: %+v %v", out, err)
	}
	if p := h.getPendingNodeProtocol(1); p != nil {
		t.Fatalf("pending marker must be cleared after online apply, got %+v", p)
	}
	if n := len(a.commandsOfType("SetProtocol")); n != 1 {
		t.Fatalf("SetProtocol sent %d times, want 1", n)
	}
}

// TestReconnectAppliesPendingProtocol guards the replay half of CROSS-001:
// with a pending marker in place, a reconnect drives a SetProtocol command,
// corrects the DB and clears the marker.
func TestReconnectAppliesPendingProtocol(t *testing.T) {
	a := newCleanupAgent(t)
	h := a.h
	h.setPendingNodeProtocol(1, 0, 0, 1)
	// 模拟握手已把 agent 上报的旧值写回 DB:
	if err := h.repo.UpdateNodeOnline(1, 1, "agent-v5.17.0", 0, 0, 0); err != nil {
		t.Fatal(err)
	}
	h.onNodeOnline(1)
	// onNodeOnline 内部与探测异步,轮询等待 SetProtocol 落地。
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if n := len(a.commandsOfType("SetProtocol")); n >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := len(a.commandsOfType("SetProtocol")); n != 1 {
		t.Fatalf("SetProtocol sent %d times, want 1", n)
	}
	if p := h.getPendingNodeProtocol(1); p != nil {
		t.Fatalf("pending marker must be cleared after replay, got %+v", p)
	}
	node, err := h.repo.GetNodeByID(1)
	if err != nil || node == nil || node.HTTP != 0 || node.TLS != 0 || node.Socks != 1 {
		t.Fatalf("node = %+v err=%v, want replayed protocol values", node, err)
	}
}

// TestNodeUpdateRejectsInvalidProtocolValues guards CROSS-017: the panel
// validates http/tls/socks as 0/1 symmetrically with the agent, so invalid
// values never reach the DB or the command channel.
func TestNodeUpdateRejectsInvalidProtocolValues(t *testing.T) {
	r, err := repo.Open(filepath.Join(t.TempDir(), "proto_invalid.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	if err := r.DB().Create(&model.Node{ID: 1, Name: "tokyo", Secret: "proto-secret-1", ServerIP: "198.51.100.1", Port: "30000", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	h := &Handler{repo: r, wsServer: ws.NewServer(r, "test-jwt-secret")}

	rec := postJSONToHandler(t, h.nodeUpdate, map[string]interface{}{"id": 1, "http": 5})
	var out response.R
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Code == 0 {
		t.Fatalf("invalid protocol value must be rejected: %+v", out)
	}
	node, err := r.GetNodeByID(1)
	if err != nil || node == nil || node.HTTP != 0 {
		t.Fatalf("DB must keep old values, node = %+v err=%v", node, err)
	}
}
