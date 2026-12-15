package proxy

import "testing"

func TestDNSKeysAndConfig(t *testing.T) {
	if dnsNodeKey("s", "") != computeNodeKey("s") || dnsNodeKey("s", "192.0.2.1") == dnsNodeKey("s", "2001:db8::1") {
		t.Fatal("bridge reused with other resolver")
	}
	if got := bridgeResolvers("dns:\n  nameserver: [192.0.2.1, tls://test.invalid, '2001:db8::1']"); len(got) != 2 {
		t.Fatal(got)
	}
	if got := singBoxDNS("192.0.2.1")["servers"].([]any)[0].(map[string]any)["server"]; got != "192.0.2.1" {
		t.Fatal(got)
	}
}
