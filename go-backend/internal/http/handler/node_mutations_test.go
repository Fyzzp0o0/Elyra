package handler

import "testing"

// TestDefaultNodeForwardMode guards the nftables write-path cleanup (P1-5):
// every historical or stale input must normalize to "agent", the only
// supported forward mode.
func TestDefaultNodeForwardMode(t *testing.T) {
	for _, in := range []string{"", "nftables", "NFTABLES", " nftables ", "agent", "AGENT", "whatever"} {
		if got := defaultNodeForwardMode(in); got != "agent" {
			t.Fatalf("defaultNodeForwardMode(%q) = %q, want agent", in, got)
		}
	}
}

// TestNormalizeNodeRenewalCycle covers the renewal-cycle input mapping.
func TestNormalizeNodeRenewalCycle(t *testing.T) {
	cases := map[string]string{
		"":            "",
		"month":       "month",
		"quarter":     "quarter",
		"year":        "year",
		"6m":          "6m",
		"24m":         "2y",
		" 3M ":        "quarter",
		"13m":         "13m",
		"not-a-cycle": "",
	}
	for in, want := range cases {
		if got := normalizeNodeRenewalCycle(in); got != want {
			t.Fatalf("normalizeNodeRenewalCycle(%q) = %q, want %q", in, got, want)
		}
	}
}
