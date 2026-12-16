package repo

import (
	"path/filepath"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

// TestRecordSubscriptionPullPrunesAmortized guards ELYRA-034: the per-pull
// transaction is replaced by an insert plus a 1/16-amortized prune that
// keeps the keepPerSub semantics intact.
func TestRecordSubscriptionPullPrunesAmortized(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "pull-prune.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = r.Close() })
	now := time.Now().UnixMilli()
	for i := 0; i < 40; i++ {
		entry := &model.SubscriptionPullLog{SubscriptionID: 7, CreatedTime: now + int64(i), IP: "192.0.2.1"}
		if err := r.RecordSubscriptionPull(entry, 3, 0); err != nil {
			t.Fatal(err)
		}
	}
	var count int64
	if err := r.db.Model(&model.SubscriptionPullLog{}).Where("subscription_id = ?", 7).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	// 摊销语义:两次修剪之间最多积压 keepPerSub + (间隔-1) 行。
	if max := int64(3 + subscriptionPullPruneEvery - 1); count > max {
		t.Fatalf("keepPerSub=3 but %d rows remain, want <= %d", count, max)
	}
	if count >= 40 {
		t.Fatal("prune never ran: all 40 rows remain")
	}
}
