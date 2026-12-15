package proxy

import (
	"net/netip"
	"strings"
)

// Keep imported DNS text on the original node. Forward only literal resolver
// addresses to the other runtimes; never copy opaque YAML into their configs.
func bridgeResolvers(raw string) []string {
	var result []string
	parsed := parseDnsConfig(raw)
	servers, _ := parsed["servers"].([]any)
	for _, it := range servers {
		text, _ := it.(string)
		ip, err := netip.ParseAddr(strings.TrimSpace(text))
		if err == nil && ip.Zone() == "" && !ip.IsUnspecified() && !ip.IsMulticast() {
			result = append(result, ip.String())
		}
	}
	return result
}
func dnsNodeKey(src, raw string) string {
	if servers := bridgeResolvers(raw); len(servers) > 0 {
		src += "\x00dns:" + strings.Join(servers, ",")
	}
	return computeNodeKey(src)
}
func singBoxDNS(raw string) map[string]any {
	base := defaultSingBoxDNSConfig()
	if ips := bridgeResolvers(raw); len(ips) > 0 {
		base["servers"] = []any{map[string]any{"type": "udp", "tag": "public-dns", "server": ips[0]}}
		base["strategy"] = "prefer_ipv4"
	}
	return base
}
