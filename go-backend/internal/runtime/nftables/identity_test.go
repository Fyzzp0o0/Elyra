package nftables

import (
	"testing"
)

func TestCounterIdentityAliases(t *testing.T) {
	for _, prefix := range []string{"elyra", "elyra"} {
		sample, ok := ParseCounterComment(prefix + " forward:42 to-target tcp epoch")
		if !ok || sample.ForwardID != 42 || sample.Epoch != "epoch" {
			t.Fatalf("%s: %+v", prefix, sample)
		}
	}
}

// A node added after the rename never touches elyra tables: on a server that
// also runs another panel they belong to that panel.
