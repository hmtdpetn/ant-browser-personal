package proxy

import (
	"encoding/base64"
	"testing"

	"ant-chrome/backend/internal/config"
)

func TestVMessAlterIDCompatibility(t *testing.T) {
	raw := "vmess://" + base64.StdEncoding.EncodeToString([]byte("{\"add\":\"test.invalid\",\"port\":443,\"id\":\"test-id\",\"aid\":\"1\",\"net\":\"ws\",\"path\":\"/test\",\"host\":\"test.invalid\",\"tls\":\"tls\"}"))
	for _, src := range []string{raw, "- {name: test, type: vmess, server: test.invalid, port: 443, uuid: test-id, alterId: 1, tls: true, network: ws, ws-opts: {path: /test, headers: {Host: test.invalid}}}"} {
		if _, _, err := ParseProxyNode(src); err == nil {
			t.Fatal("Xray conversion dropped alterId")
		}
		if ok, err := ValidateProxyConfig(src, nil, ""); !ok {
			t.Fatal(err)
		}
		for stack, want := range map[string]string{"xray": "sing-box", "mihomo": "mihomo"} {
			r, err := ResolveProxyKernelForConnector(src, nil, "", stack)
			if err != nil || r.Kernel != want {
				t.Fatalf("stack %s resolution %+v %v", stack, r, err)
			}
		}
		if _, err := ResolveProxyKernel(src, nil, "", "xray"); err == nil {
			t.Fatal("explicit incompatible kernel must fail")
		}
		r, err := ResolveProxyKernelForConnector("", []config.BrowserProxy{{ProxyId: "id", ProxyConfig: src, PreferredKernel: "mihomo"}}, "id", "xray")
		if err != nil || r.Kernel != "mihomo" {
			t.Fatal(r, err)
		}
		ob, err := BuildSingBoxOutbound(src)
		if err != nil || ob["alter_id"] != 1 || ob["server_port"] != 443 || ob["uuid"] != "test-id" {
			t.Fatal(ob, err)
		}
		if ob["tls"].(map[string]any)["enabled"] != true || ob["transport"].(map[string]any)["path"] != "/test" {
			t.Fatal(ob)
		}
		v, err := buildMihomoNode(src)
		if err != nil || v["alterId"] != 1 {
			t.Fatal(v, err)
		}
	}
	modern := "vmess://" + base64.StdEncoding.EncodeToString([]byte("{\"add\":\"test.invalid\",\"port\":443,\"id\":\"test-id\",\"aid\":0}"))
	if out, err := buildOutboundVmess(modern); err != nil || out["protocol"] != "vmess" {
		t.Fatal("numeric port rejected", err)
	}
	for _, v := range []string{"0", "'0'", "0 "} {
		r, e := ResolveProxyKernel("type: vmess\nalterId: "+v, nil, "", "")
		if e != nil || r.Kernel != "xray" {
			t.Fatal(r, e)
		}
	}
	if _, err := ResolveProxyKernel("type: vmess\nalterId: garbage", nil, "", ""); err == nil {
		t.Fatal("invalid alterId accepted")
	}
}
