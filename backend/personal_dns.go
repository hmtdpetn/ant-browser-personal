package backend

import (
	"errors"
	"net/netip"
	"strings"
)

type PersonalDNS struct {
	Mode    string `json:"mode"`
	Address string `json:"address"`
}

func (a *App) PersonalDNSGet() (PersonalDNS, error) {
	d := PersonalDNS{Mode: "node"}
	err := a.readOption("dns", &d)
	return d, err
}
func (a *App) PersonalDNSSave(d PersonalDNS) error {
	switch d.Mode {
	case "node", "default":
		d.Address = ""
	case "custom":
		ip, err := netip.ParseAddr(strings.TrimSpace(d.Address))
		if err != nil || ip.Zone() != "" || ip.IsUnspecified() || ip.IsMulticast() {
			return errors.New("请输入一个有效的 IPv4 或 IPv6 解析器地址")
		}
		d.Address = ip.String()
	default:
		return errors.New("请选择 DNS 来源")
	}
	return a.writeOption("dns", d)
}
func (a *App) effectiveDNS(nodes []BrowserProxy) []BrowserProxy {
	d, err := a.PersonalDNSGet()
	if err != nil || d.Mode == "node" {
		return nodes
	}
	out := append([]BrowserProxy(nil), nodes...)
	for i := range out {
		out[i].DnsServers = d.Address
	}
	return out
}
