package handler

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go-backend/internal/http/response"
	"go-backend/internal/store/model"
)

// TestTunnelUpdatePartialFailureKeepsHealthyNodeRuntime guards ELYRA-004
// (T-007): when the exit node is offline, the update must NOT roll back by
// deleting the healthy entry node's freshly applied runtime. The offline
// error is deferable, so the API reports success and the exit node gets its
// config from the reconnect reconciliation.
func TestTunnelUpdatePartialFailureKeepsHealthyNodeRuntime(t *testing.T) {
	a := newCleanupAgent(t) // node 1 online
	h := a.h
	r := h.repo

	if err := r.DB().Create(&model.Node{ID: 2, Name: "exit", Secret: "exit-secret-2", ServerIP: "198.51.100.2", Port: "31000-31010", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.DB().Create(&model.Tunnel{
		ID: 42, Name: "t", Type: 2, Status: 1, Protocol: "elyrax", Transport: "tcp",
		InIP: sql.NullString{String: "127.0.0.1", Valid: true}, Secret: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, c := range []model.ChainTunnel{
		{TunnelID: 42, NodeID: 1, ChainType: "1"},
		{TunnelID: 42, NodeID: 2, ChainType: "3"},
	} {
		if err := r.DB().Create(&c).Error; err != nil {
			t.Fatal(err)
		}
	}

	rec := httptest.NewRecorder()
	h.tunnelUpdate(rec, httptest.NewRequest("POST", "/api/v1/tunnel/update",
		strings.NewReader(`{"id":42,"type":2,"name":"t","inNodeId":[{"nodeId":1}],"outNodeId":[{"nodeId":2,"port":31002}]}`)))

	var payload response.R
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Code != 0 {
		t.Fatalf("offline exit node must defer the update, got %+v", payload)
	}
	if n := len(a.commandsOfType("AddChains")) + len(a.commandsOfType("UpdateChains")); n == 0 {
		t.Fatal("the online entry node must receive its chain config")
	}
	if n := len(a.commandsOfType("DeleteChains")) + len(a.commandsOfType("DeleteService")); n != 0 {
		t.Fatalf("rollback must not delete the healthy node runtime, got %d delete commands", n)
	}
}

// TestDeleteNodeRepushesAffectedTunnels guards CROSS-005: deleting a node
// must clean the old runtime off the remaining nodes and re-push the tunnel
// with the corrected topology, instead of leaving entry nodes referencing a
// dead node.
func TestDeleteNodeRepushesAffectedTunnels(t *testing.T) {
	a := newCleanupAgent(t) // node 1 online
	h := a.h
	r := h.repo

	if err := r.DB().Create(&model.Node{ID: 2, Name: "exit", Secret: "exit-secret-2", ServerIP: "198.51.100.2", Port: "31000-31010", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.DB().Create(&model.Node{ID: 3, Name: "exit2", Secret: "exit-secret-3", ServerIP: "198.51.100.3", Port: "31000-31010", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.DB().Create(&model.Tunnel{
		ID: 42, Name: "t", Type: 2, Status: 1, Protocol: "elyrax", Transport: "tcp",
		InIP:   sql.NullString{String: "127.0.0.1", Valid: true},
		Secret: "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef",
	}).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []model.ChainTunnel{
		{TunnelID: 42, NodeID: 1, ChainType: "1"},
		{TunnelID: 42, NodeID: 2, ChainType: "3", Port: sql.NullInt64{Int64: 31001, Valid: true}},
		{TunnelID: 42, NodeID: 3, ChainType: "3", Port: sql.NullInt64{Int64: 31002, Valid: true}},
	} {
		c := row
		if err := r.DB().Create(&c).Error; err != nil {
			t.Fatal(err)
		}
	}

	if _, err := h.deleteNode(2, false, false); err != nil {
		t.Fatalf("deleteNode: %v", err)
	}
	if node, err := r.GetNodeByID(2); err == nil && node != nil {
		t.Fatalf("node 2 must be gone, got %+v", node)
	}
	if n := len(a.commandsOfType("DeleteChains")); n == 0 {
		t.Fatal("remaining entry node must receive DeleteChains for the stale topology")
	}
	if n := len(a.commandsOfType("AddChains")) + len(a.commandsOfType("UpdateChains")); n == 0 {
		t.Fatal("remaining entry node must receive the re-pushed chain")
	}
}

// TestTunnelCreateFailureLeavesNoGhostRecord guards ELYRA-017: when the
// federation apply fails AND the cleanup release also fails, the local
// tunnel record must still be deleted — a "create failed" must never leave
// a ghost tunnel behind.
func TestTunnelCreateFailureLeavesNoGhostRecord(t *testing.T) {
	remote := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		http.Error(w, "peer unavailable", http.StatusServiceUnavailable)
	}))
	defer remote.Close()
	r, h := consumerCleanupFixture(t, remote.URL)
	if err := r.DB().Create(&model.Node{ID: 2, Name: "entry", Secret: "entry", ServerIP: "127.0.0.2", Port: "31000-31010", Status: 1}).Error; err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.tunnelCreate(rec, httptest.NewRequest("POST", "/api/v1/tunnel/create",
		strings.NewReader(`{"name":"ghost-t","type":2,"inNodeId":[{"nodeId":2}],"outNodeId":[{"nodeId":1,"port":31002}]}`)))
	var payload response.R
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if payload.Code == 0 {
		t.Fatalf("create with failing remote exit must fail, got %+v", payload)
	}
	var cnt int64
	if err := r.DB().Table("tunnel").Where("name = ?", "ghost-t").Count(&cnt).Error; err != nil {
		t.Fatal(err)
	}
	if cnt != 0 {
		t.Fatalf("ghost tunnel record remains: %d", cnt)
	}
}
