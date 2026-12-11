package repo

import (
	"path/filepath"
	"testing"

	"go-backend/internal/store/model"
)

func TestApplyInboundTrafficFromForwards(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "inbound_traffic.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer r.Close()

	nd := &model.Node{
		ID:       1,
		Name:     "n1",
		ServerIP: "1.2.3.4",
		Secret:   "s",
	}
	if err := r.db.Create(nd).Error; err != nil {
		t.Fatalf("create node: %v", err)
	}
	inb := &model.NodeInbound{
		ID:       801,
		NodeID:   1,
		Name:     "test inbound",
		Protocol: "vless",
		Listen:   "0.0.0.0",
		Port:     443,
		Enabled:  1,
	}
	if err := r.db.Create(inb).Error; err != nil {
		t.Fatalf("create inbound: %v", err)
	}
	rel := &model.NodeInboundRelay{
		InboundID: inb.ID,
		ForwardID: 901,
		Name:      "test relay",
		Managed:   1,
	}
	if err := r.db.Create(rel).Error; err != nil {
		t.Fatalf("create relay: %v", err)
	}
	if err := r.ApplyInboundTrafficFromForwards([]InboundForwardTrafficDelta{
		{ForwardID: 901, BytesIn: 300, BytesOut: 500},
		{ForwardID: 9999, BytesIn: 42, BytesOut: 43},
	}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	var got model.NodeInbound
	if err := r.db.First(&got, inb.ID).Error; err != nil {
		t.Fatalf("reload: %v", err)
	}
	if got.UploadBytes != 300 || got.DownloadBytes != 500 {
		t.Fatalf("inbound bytes = %d/%d, want 300/500", got.UploadBytes, got.DownloadBytes)
	}
}
