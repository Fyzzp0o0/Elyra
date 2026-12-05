package kernel

import (
	"strings"
	"testing"
)

func TestRealityShellSpecMaterial(t *testing.T) {
	s, err := NewRealityShellSpec(44300, 44500, "www.microsoft.com", "tun-out")
	if err != nil {
		t.Fatal(err)
	}
	if s.PrivateKey == "" || s.PublicKey == "" || len(s.ShortID) != 16 {
		t.Fatal("key material incomplete")
	}
	in := s.Inbound()
	if in["type"] != "vless" || in["listen_port"] != 44300 {
		t.Fatalf("bad inbound: %+v", in)
	}
	tls := in["tls"].(obj)
	reality := tls["reality"].(obj)
	if reality["private_key"] != s.PrivateKey || tls["server_name"] != "www.microsoft.com" {
		t.Fatal("tls/reality fields wrong")
	}
	out := s.Outbound("1.2.3.4")
	if out["type"] != "vless" || out["server"] != "1.2.3.4" {
		t.Fatalf("bad outbound: %+v", out)
	}
	otls := out["tls"].(obj)
	oreality := otls["reality"].(obj)
	if oreality["public_key"] != s.PublicKey || oreality["short_id"] != s.ShortID {
		t.Fatal("outbound reality fields wrong")
	}
}

func TestRenderSingboxWithRealityExtras(t *testing.T) {
	s, err := NewRealityShellSpec(44300, 44500, "www.microsoft.com", "tun-out")
	if err != nil {
		t.Fatal(err)
	}
	target, route := s.TargetOutbound()
	content, err := renderSingbox(nil, RenderOptions{
		ExtraInbounds:  []interface{}{s.Inbound()},
		ExtraOutbounds: []interface{}{s.Outbound("203.0.113.10"), target},
		ExtraRoutes:    []interface{}{route},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"tunnel-reality-in", "xtls-rprx-vision", s.PrivateKey, "tunnel-reality-target", "203.0.113.10"} {
		if !strings.Contains(content, want) {
			t.Fatalf("rendered config missing %q:\n%s", want, content)
		}
	}
}
