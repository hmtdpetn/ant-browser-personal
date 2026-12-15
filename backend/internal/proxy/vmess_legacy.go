package proxy

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// ParseVMessURI normalizes a base64 VMess subscription record.
func ParseVMessURI(raw string) (map[string]any, error) { return vmessNode(raw) }

// Legacy VMess needs the original alter ID. Modern Xray must never
// silently dial it as AEAD (alter ID zero).
func vmessNode(src string) (map[string]any, error) {
	src = strings.TrimSpace(src)
	var node map[string]any
	if strings.HasPrefix(strings.ToLower(src), "vmess://") {
		b, err := decodeBase64String(src[len("vmess://"):])
		var raw map[string]any
		if err != nil || json.Unmarshal(b, &raw) != nil {
			return nil, fmt.Errorf("VMess 链接格式无效")
		}
		node = map[string]any{
			"type": "vmess", "name": getMapString(raw, "ps"), "server": getMapString(raw, "add"), "port": getMapInt(raw, "port"), "uuid": getMapString(raw, "id"),
			"network": getMapString(raw, "net"), "cipher": getMapString(raw, "scy"), "servername": getMapString(raw, "sni"),
			"tls":     strings.EqualFold(getMapString(raw, "tls"), "tls"),
			"alterId": firstNonEmptyMapString(raw, "aid", "alterId", "alter_id"),
		}
		if getMapString(node, "name") == "" {
			node["name"] = "vmess"
		}
		if getMapString(node, "cipher") == "" {
			node["cipher"] = "auto"
		}
		if getMapString(raw, "alpn") != "" {
			node["alpn"] = splitCommaList(getMapString(raw, "alpn"))
		}
		if getMapString(raw, "fp") != "" {
			node["client-fingerprint"] = getMapString(raw, "fp")
		}
		if getMapString(node, "network") == "ws" {
			opts := map[string]any{"path": getMapString(raw, "path")}
			if host := getMapString(raw, "host"); host != "" {
				opts["headers"] = map[string]any{"Host": host}
			}
			node["ws-opts"] = opts
		}
		if getMapString(node, "network") == "grpc" {
			node["grpc-opts"] = map[string]any{"grpc-service-name": getMapString(raw, "path")}
		}
	} else {
		var payload any
		if yaml.Unmarshal([]byte(src), &payload) != nil {
			return nil, fmt.Errorf("VMess 配置格式无效")
		}
		node = pickClashNode(payload)
		if node == nil || !strings.EqualFold(getMapString(node, "type"), "vmess") {
			return nil, fmt.Errorf("缺少 VMess 配置")
		}
	}
	aid, err := vmessAlterID(node)
	if err != nil {
		return nil, err
	}
	node["alterId"] = aid
	return node, nil
}

func vmessAlterID(node map[string]any) (int, error) {
	id := firstNonEmptyMapString(node, "alterId", "alter-id", "alter_id", "aid", "alterid")
	if id == "" {
		id = "0"
	}
	aid, err := strconv.ParseUint(id, 10, 16)
	if err != nil {
		return 0, fmt.Errorf("VMess alterId 必须是 0 至 65535 的整数")
	}
	return int(aid), nil
}

func legacyVMess(src string) bool {
	if !strings.HasPrefix(strings.ToLower(src), "vmess://") && !strings.Contains(strings.ToLower(src), "vmess") {
		return false
	}
	node, err := vmessNode(src)
	return err == nil && getMapInt(node, "alterId") > 0
}

func singBoxVMess(src string) (map[string]any, error) {
	node, err := vmessNode(src)
	if err != nil {
		return nil, err
	}
	host, port, id := getMapString(node, "server"), getMapInt(node, "port"), getMapString(node, "uuid")
	if host == "" || port <= 0 || port > 65535 || id == "" {
		return nil, fmt.Errorf("VMess 需要有效的 server、port 和 uuid")
	}
	cipher := getMapString(node, "cipher")
	if cipher == "" {
		cipher = "auto"
	}
	out := map[string]any{"type": "vmess", "tag": "proxy-out", "server": host, "server_port": port, "uuid": id, "security": cipher, "alter_id": getMapInt(node, "alterId")}
	if getMapBool(node, "tls") || getMapString(node, "tls") == "tls" {
		opts := map[string]any{"enabled": true, "insecure": getMapBool(node, "skip-cert-verify")}
		if sni := firstNonEmptyMapString(node, "servername", "sni"); sni != "" {
			opts["server_name"] = sni
		}
		applySingBoxTLSClientOptionsFromClash(node, opts)
		out["tls"] = opts
	}
	switch strings.ToLower(getMapString(node, "network")) {
	case "", "tcp":
	case "ws":
		ws := buildClashWSSettings(node)
		ws["type"] = "ws"
		out["transport"] = ws
	case "grpc":
		out["transport"] = map[string]any{"type": "grpc", "service_name": getMapString(buildClashGRPCSettings(node), "serviceName")}
	default:
		return nil, fmt.Errorf("该 VMess 传输方式暂不支持 sing-box，请明确选择兼容的内核")
	}
	return out, nil
}
