package handler

import (
	"testing"
	"time"
)

func TestAutoUpgradeInWindow(t *testing.T) {
	cases := []struct {
		window string
		now    string // HH:MM
		want   bool
	}{
		{"03:00-06:00", "03:00", true},
		{"03:00-06:00", "05:59", true},
		{"03:00-06:00", "06:00", false},
		{"03:00-06:00", "12:00", false},
		{"23:00-02:00", "23:30", true},
		{"23:00-02:00", "01:00", true},
		{"23:00-02:00", "12:00", false},
		{"bad", "03:00", false},
	}
	for _, c := range cases {
		now, _ := time.Parse("15:04", c.now)
		got := autoUpgradeInWindow(c.window, now)
		if got != c.want {
			t.Fatalf("window=%s now=%s got=%v want=%v", c.window, c.now, got, c.want)
		}
	}
}
