package repo

import (
	"path/filepath"
	"testing"
	"time"

	"go-backend/internal/store/model"
)

func TestPurgeSubscriptionTrafficBefore(t *testing.T) {
	r, err := Open(filepath.Join(t.TempDir(), "purge.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()

	sub := model.Subscription{Name: "purge", Token: "purge", UploadBytes: 100, DownloadBytes: 50}
	if err := r.db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}

	old1 := time.Now().Add(-500 * 24 * time.Hour).UnixMilli()
	old2 := time.Now().Add(-401 * 24 * time.Hour).UnixMilli()
	recent := time.Now().Add(-7 * 24 * time.Hour).UnixMilli()
	for _, h := range []int64{old1, old2, recent} {
		row := model.SubscriptionTraffic{
			SubscriptionID: sub.ID,
			Hour:           h,
			BucketMinutes:  15,
			UploadBytes:    1,
			DownloadBytes:  2,
		}
		if err := r.db.Create(&row).Error; err != nil {
			t.Fatal(err)
		}
	}

	cutoff := time.Now().Add(-400 * 24 * time.Hour).UnixMilli()
	deleted, err := r.PurgeSubscriptionTrafficBefore(cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 2 {
		t.Fatalf("purged %d rows, want 2", deleted)
	}

	var rows []model.SubscriptionTraffic
	if err := r.db.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Hour != recent {
		t.Fatalf("retention left unexpected rows: %v", rows)
	}
}
