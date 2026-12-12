package repo

import (
	"path/filepath"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

func TestApplySubscriptionTrafficFromForwards(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "sub_traffic.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer r.Close()

	inb := &model.NodeInbound{
		ID: 801, NodeID: 1, Name: "inb", Protocol: "vless", Listen: "0.0.0.0", Port: 443, Enabled: 1,
	}
	if err := r.db.Create(inb).Error; err != nil {
		t.Fatal(err)
	}
	rel := &model.NodeInboundRelay{InboundID: 801, ForwardID: 901, Name: "rel", Managed: 1}
	if err := r.db.Create(rel).Error; err != nil {
		t.Fatal(err)
	}
	sub := &model.Subscription{ID: 501, Name: "s1", Token: "tok-sub-forward", Kind: "own", InboundIDs: "801"}
	if err := r.db.Create(sub).Error; err != nil {
		t.Fatal(err)
	}
	subAll := &model.Subscription{ID: 502, Name: "s2", Token: "tok-sub-all", Kind: "own", SourceAll: 1}
	if err := r.db.Create(subAll).Error; err != nil {
		t.Fatal(err)
	}

	if err := r.ApplySubscriptionTrafficFromForwards([]InboundForwardTrafficDelta{
		{ForwardID: 901, BytesIn: 300, BytesOut: 500},
		{ForwardID: 9999, BytesIn: 42, BytesOut: 43},
	}, time.Now()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	var got model.Subscription
	if err := r.db.First(&got, 501).Error; err != nil {
		t.Fatal(err)
	}
	if got.UploadBytes != 300 || got.DownloadBytes != 500 {
		t.Fatalf("sub 501 bytes = %d/%d, want 300/500", got.UploadBytes, got.DownloadBytes)
	}
	var got2 model.Subscription
	if err := r.db.First(&got2, 502).Error; err != nil {
		t.Fatal(err)
	}
	if got2.UploadBytes != 300 || got2.DownloadBytes != 500 {
		t.Fatalf("sourceAll sub 502 bytes = %d/%d, want 300/500", got2.UploadBytes, got2.DownloadBytes)
	}
	var rows []model.SubscriptionTraffic
	if err := r.db.Where("subscription_id IN ?", []int64{501, 502}).Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("subscription_traffic rows = %d, want 2", len(rows))
	}
}

// TestSubscriptionTrafficViaNodeGroup:订阅经节点组间接引用入站
// (现网形态:订阅 group_ids → 组 inbound_ids → 中继 → 转发)。
func TestSubscriptionTrafficViaNodeGroup(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "sub_group.db"))
	if err != nil {
		t.Fatalf("Open() error = %v", err)
	}
	defer r.Close()

	inb := &model.NodeInbound{
		ID: 803, NodeID: 1, Name: "inb", Protocol: "vless", Listen: "0.0.0.0", Port: 443, Enabled: 1,
	}
	if err := r.db.Create(inb).Error; err != nil {
		t.Fatal(err)
	}
	if err := r.db.Create(&model.NodeInboundRelay{InboundID: 803, ForwardID: 903, Name: "rel", Managed: 1}).Error; err != nil {
		t.Fatal(err)
	}
	grp := &model.NodeGroup{ID: 301, Name: "g1", InboundIDs: "803"}
	if err := r.db.Create(grp).Error; err != nil {
		t.Fatal(err)
	}
	sub := &model.Subscription{ID: 503, Name: "s3", Token: "tok-sub-grp", Kind: "own", GroupIDs: "301"}
	if err := r.db.Create(sub).Error; err != nil {
		t.Fatal(err)
	}

	if err := r.ApplySubscriptionTrafficFromForwards([]InboundForwardTrafficDelta{
		{ForwardID: 903, BytesIn: 700, BytesOut: 900},
	}, time.Now()); err != nil {
		t.Fatalf("apply: %v", err)
	}
	var got model.Subscription
	if err := r.db.First(&got, 503).Error; err != nil {
		t.Fatal(err)
	}
	if got.UploadBytes != 700 || got.DownloadBytes != 900 {
		t.Fatalf("group-linked sub bytes = %d/%d, want 700/900", got.UploadBytes, got.DownloadBytes)
	}
}
