package handler

import "testing"

// TestNormalizeForwardProxyProtocol covers the legacy ProxyProtocol flag
// mapping used when building forward service configs.
func TestNormalizeForwardProxyProtocol(t *testing.T) {
	cases := []struct {
		name                  string
		legacy, receive, send int
		wantReceive, wantSend int
	}{
		{"all zero", 0, 0, 0, 0, 0},
		{"legacy maps to send only", 2, 0, 0, 0, 2},
		{"explicit send wins over legacy", 1, 0, 2, 0, 2},
		{"receive kept with legacy send", 2, 1, 0, 1, 2},
		{"both explicit untouched", 0, 1, 2, 1, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			receive, send := normalizeForwardProxyProtocol(tc.legacy, tc.receive, tc.send)
			if receive != tc.wantReceive || send != tc.wantSend {
				t.Fatalf("normalizeForwardProxyProtocol(%d,%d,%d) = (%d,%d), want (%d,%d)",
					tc.legacy, tc.receive, tc.send, receive, send, tc.wantReceive, tc.wantSend)
			}
		})
	}
}
