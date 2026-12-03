package repo

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	gsqlite "github.com/glebarez/sqlite"
	"go-backend/internal/store/model"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newArchiveTestRepo(t *testing.T) *Repository {
	t.Helper()
	db, err := gorm.Open(gsqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() {
		sqlDB, _ := db.DB()
		if sqlDB != nil {
			_ = sqlDB.Close()
		}
	})
	r := &Repository{db: db}
	if err := db.AutoMigrate(&model.Node{}, &model.Tunnel{}, &model.ChainTunnel{}, &model.Forward{}, &model.ForwardPort{}, &model.FederationTunnelBinding{}, &model.NodeKernel{}, &model.NodeTraffic{}, &model.NodeArchive{}, &model.NodeInbound{}, &model.NodeInboundCounter{}, &model.NodeInboundRelay{}, &model.NodePortMux{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return r
}

func seedArchiveNode(t *testing.T, r *Repository, name string) (nodeID int64, tunnelID int64, forwardID int64) {
	t.Helper()
	now := time.Now().UnixMilli()
	node := model.Node{Name: name, Secret: "node-secret", ServerIP: "1.2.3.4", Port: "10000-20000", CreatedTime: now, Status: 1}
	if err := r.db.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	nodeID = node.ID
	tunnel := model.Tunnel{Name: "t-" + name, CreatedTime: now, UpdatedTime: now}
	if err := r.db.Create(&tunnel).Error; err != nil {
		t.Fatalf("create tunnel: %v", err)
	}
	tunnelID = tunnel.ID
	hop := model.ChainTunnel{TunnelID: tunnelID, NodeID: nodeID, ChainType: "1", Inx: sql.NullInt64{Int64: 1, Valid: true}}
	if err := r.db.Create(&hop).Error; err != nil {
		t.Fatalf("create hop: %v", err)
	}
	fwd := model.Forward{Name: "f-" + name, CreatedTime: now, UpdatedTime: now}
	if err := r.db.Create(&fwd).Error; err != nil {
		t.Fatalf("create forward: %v", err)
	}
	forwardID = fwd.ID
	fp := model.ForwardPort{ForwardID: forwardID, NodeID: nodeID, Port: 20001}
	if err := r.db.Create(&fp).Error; err != nil {
		t.Fatalf("create forward port: %v", err)
	}
	k := model.NodeKernel{NodeID: nodeID, KernelType: "singbox", Version: "latest", CreatedTime: now, UpdatedTime: now}
	if err := r.db.Create(&k).Error; err != nil {
		t.Fatalf("create kernel: %v", err)
	}
	nt := model.NodeTraffic{NodeID: nodeID, Hour: now / 3600000, InBytes: 11, OutBytes: 22}
	if err := r.db.Create(&nt).Error; err != nil {
		t.Fatalf("create traffic: %v", err)
	}
	return nodeID, tunnelID, forwardID
}

func TestArchiveNodeCascadeKeepsTrafficAndRestoreRebuilds(t *testing.T) {
	r := newArchiveTestRepo(t)
	nodeID, _, _ := seedArchiveNode(t, r, "A")

	archiveID, err := r.ArchiveNodeCascade(nodeID, "delete")
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	// 节点与引用已删,流量历史保留。
	var n int64
	r.db.Model(&model.Node{}).Where("id = ?", nodeID).Count(&n)
	if n != 0 {
		t.Fatalf("node should be deleted, count=%d", n)
	}
	r.db.Model(&model.NodeTraffic{}).Where("node_id = ?", nodeID).Count(&n)
	if n != 1 {
		t.Fatalf("traffic history should survive, count=%d", n)
	}

	restoredID, err := r.RestoreNodeArchive(archiveID)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restoredID != nodeID {
		t.Fatalf("id should be reused, got %d want %d", restoredID, nodeID)
	}
	var hops []model.ChainTunnel
	r.db.Where("node_id = ?", restoredID).Find(&hops)
	if len(hops) != 1 {
		t.Fatalf("hop not restored, got %d", len(hops))
	}
	var fps []model.ForwardPort
	r.db.Where("node_id = ?", restoredID).Find(&fps)
	if len(fps) != 1 {
		t.Fatalf("forward port not restored, got %d", len(fps))
	}
	var ks []model.NodeKernel
	r.db.Where("node_id = ?", restoredID).Find(&ks)
	if len(ks) != 1 || ks[0].Status != "pending" {
		t.Fatalf("kernel not restored as pending: %+v", ks)
	}
	// 归档行在恢复后清除。
	if _, err := r.GetNodeArchive(archiveID); err == nil {
		t.Fatalf("archive row should be removed after restore")
	}
	// 恢复的节点离线。
	var restored model.Node
	r.db.Where("id = ?", restoredID).First(&restored)
	if restored.Status != 0 {
		t.Fatalf("restored node should be offline, status=%d", restored.Status)
	}
}

func TestArchiveInboundKeepsFullXrayConfigAndRestores(t *testing.T) {
	r := newArchiveTestRepo(t)
	now := time.Now().UnixMilli()
	node := model.Node{Name: "C", Secret: "node-secret", ServerIP: "1.2.3.4", Port: "10000-20000", CreatedTime: now, Status: 1}
	if err := r.db.Create(&node).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	nodeID := node.ID
	k := model.NodeKernel{NodeID: nodeID, KernelType: "xray", Version: "latest", CreatedTime: now, UpdatedTime: now}
	if err := r.db.Create(&k).Error; err != nil {
		t.Fatalf("create kernel: %v", err)
	}
	inb := model.NodeInbound{
		KernelID: k.ID, NodeID: nodeID, Name: "vmess-1", Protocol: "vmess",
		Listen: "::", Port: 443, Transport: `{"network":"ws"}`, Security: `{"type":"tls"}`,
		Settings:  `{"clients":[{"id":"dee45b25-396f-4593-a78b-b4d251c542a4"}]}`,
		ShareHost: "n-ui.com", SharePort: 443, Enabled: 1, CreatedTime: now, UpdatedTime: now,
	}
	if err := r.db.Create(&inb).Error; err != nil {
		t.Fatalf("create inbound: %v", err)
	}
	counter := model.NodeInboundCounter{InboundID: inb.ID}
	if err := r.db.Create(&counter).Error; err != nil {
		t.Fatalf("create counter: %v", err)
	}
	relay := model.NodeInboundRelay{InboundID: inb.ID, ForwardID: 77, Name: "relay-1", CreatedTime: now}
	if err := r.db.Create(&relay).Error; err != nil {
		t.Fatalf("create relay: %v", err)
	}

	archiveID, err := r.ArchiveInboundCascade(inb.ID, "delete")
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	var a model.NodeArchive
	if err := r.db.Where("id = ?", archiveID).First(&a).Error; err != nil {
		t.Fatalf("archive row: %v", err)
	}
	if a.Kind != "inbound" {
		t.Fatalf("kind = %q, want inbound", a.Kind)
	}
	// 入站已删
	var count int64
	r.db.Model(&model.NodeInbound{}).Where("id = ?", inb.ID).Count(&count)
	if count != 0 {
		t.Fatalf("inbound should be deleted")
	}

	restoredID, err := r.RestoreInboundArchive(archiveID)
	if err != nil {
		t.Fatalf("restore: %v", err)
	}
	if restoredID <= 0 {
		t.Fatalf("restored id = %d", restoredID)
	}
	var got model.NodeInbound
	if err := r.db.Where("id = ?", restoredID).First(&got).Error; err != nil {
		t.Fatalf("restored inbound: %v", err)
	}
	// 完整 xray 配置原样恢复(UUID/传输/安全/分享地址)。
	if got.Protocol != "vmess" || !strings.Contains(got.Settings, "dee45b25") ||
		!strings.Contains(got.Transport, "ws") || got.ShareHost != "n-ui.com" || got.SharePort != 443 {
		t.Fatalf("config not fully restored: %+v", got)
	}
	var cnt int64
	r.db.Model(&model.NodeInboundCounter{}).Where("inbound_id = ?", restoredID).Count(&cnt)
	if cnt != 1 {
		t.Fatalf("counter not restored: %d", cnt)
	}
}

func TestArchivePurgeRemovesTrafficAndArchive(t *testing.T) {
	r := newArchiveTestRepo(t)
	nodeID, _, _ := seedArchiveNode(t, r, "B")
	archiveID, err := r.ArchiveNodeCascade(nodeID, "delete")
	if err != nil {
		t.Fatalf("archive: %v", err)
	}
	if err := r.PurgeNodeArchive(archiveID); err != nil {
		t.Fatalf("purge: %v", err)
	}
	var n int64
	r.db.Model(&model.NodeTraffic{}).Where("node_id = ?", nodeID).Count(&n)
	if n != 0 {
		t.Fatalf("traffic should be purged, count=%d", n)
	}
	if _, err := r.GetNodeArchive(archiveID); err == nil {
		t.Fatalf("archive row should be gone after purge")
	}
}
