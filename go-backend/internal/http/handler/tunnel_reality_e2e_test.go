package handler

import (
	"database/sql"
	"path/filepath"

	"go-backend/internal/kernel"
	"strings"
	"testing"

	"go-backend/internal/store/model"
	"go-backend/internal/store/repo"
)

// TestRealityShellKernelRenderE2E seeds a Reality-shelled tunnel hop and
// verifies the node's sing-box config render contains the full shell:
// Reality inbound → loopback ElyraX, loopback mixed inbound → Reality
// outbound → next hop.
func TestRealityShellKernelRenderE2E(t *testing.T) {
	dir := t.TempDir()
	r, err := repo.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	db := r.DB()
	node := &model.Node{
		Name: "hop-node", ServerIP: "1.1.1.1", TCPListenAddr: "[::]",
		Status: 1,
	}
	if err := db.Create(node).Error; err != nil {
		t.Fatal(err)
	}
	nextNode := &model.Node{
		Name: "next-node", ServerIP: "2.2.2.2", TCPListenAddr: "2.2.2.2",
		Status: 1,
	}
	if err := db.Create(nextNode).Error; err != nil {
		t.Fatal(err)
	}
	material, merr := generateRealityMaterial(1)
	if merr != nil {
		t.Fatal(merr)
	}
	tun := &model.Tunnel{
		Name: "reality-tunnel", Type: 2, Status: 1, Flow: 2,
		Transport: "adaptive", Shell: "reality",
		RealityPrivateKey: material.PrivateKey,
		RealityShortID:    material.ShortID,
		RealityServerName: material.ServerName,
		Secret:            "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
	}
	if err := db.Create(tun).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChainTunnel{
		TunnelID: tun.ID, NodeID: node.ID, ChainType: "2",
		Port: nullInt64(21001), Inx: nullInt64(1), Protocol: nullStr("elyrax"),
	}).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.ChainTunnel{
		TunnelID: tun.ID, NodeID: nextNode.ID, ChainType: "3",
		Port: nullInt64(21002), Inx: nullInt64(2), Protocol: nullStr("elyrax"),
	}).Error; err != nil {
		t.Fatal(err)
	}
	k := &model.NodeKernel{
		NodeID: node.ID, KernelType: "singbox", Version: "1.11.0",
		Enabled: 1,
	}
	if err := db.Create(k).Error; err != nil {
		t.Fatal(err)
	}

	h := New(r, "test-secret")
	payload, _, err := h.buildKernelApplyPayloadWith(k, nil)
	if err != nil {
		t.Fatal(err)
	}
	files, _ := payload["files"].([]kernel.File)
	if len(files) == 0 {
		t.Fatalf("no rendered files: %+v", payload)
	}
	content := files[0].Content
	if content == "" {
		t.Fatal("empty config content")
	}

	for _, want := range []string{
		"tunnel-reality-in",
		"xtls-rprx-vision",
		material.ServerName,
		"override_address",
		"41001", // destPort = 21001 + 20000
		"31001", // loopback dial = 21001 + 10000
		"2.2.2.2",
		"21002",
		material.ShortID,
	} {
		if !strings.Contains(content, want) {
			t.Fatalf("rendered config missing %q:\n%s", want, content)
		}
	}
}

// TestRealityShellExtrasEmptyNode:无 Reality 跳的节点返回空注入。
func TestRealityShellExtrasEmptyNode(t *testing.T) {
	dir := t.TempDir()
	r, err := repo.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	h := New(r, "t")
	in, out, routes, err := h.realityShellExtras(9999)
	if err != nil {
		t.Fatal(err)
	}
	if len(in) != 0 || len(out) != 0 || len(routes) != 0 {
		t.Fatalf("expected empty extras, got %d/%d/%d", len(in), len(out), len(routes))
	}
}

func nullInt64(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: true} }
func nullStr(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }
