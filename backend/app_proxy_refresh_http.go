package backend

import (
	"net/http"
	"strings"
	"time"

	"ant-chrome/backend/internal/browser"
	"ant-chrome/backend/internal/proxy"
	"gopkg.in/yaml.v3"
)

// Refresh the caller's existing subscription only. Do not accept an arbitrary
// fetch URL, and do not resurrect entries ignored by the desktop client.
func (a *App) refreshProxySource(w http.ResponseWriter, r *http.Request, dao *browser.SQLiteProxyDAO, items []BrowserProxy, id string) {
	var opts struct{}
	if !readProxyJSON(w, r, &opts) {
		return
	}
	indices := map[string]int{}
	var source BrowserProxy
	for i, p := range items {
		if p.SourceID != id {
			continue
		}
		if _, dup := indices[p.ProxyName]; dup || (source.SourceURL != "" && source.SourceURL != p.SourceURL) {
			proxyAPIError(w, 409, "ambiguous source or proxy name")
			return
		}
		indices[p.ProxyName] = i
		source = p
	}
	if source.SourceURL == "" {
		proxyAPIError(w, 404, "subscription not found")
		return
	}
	response, err := a.browserProxyFetchClashByURL(source.SourceURL, ClashSubscriptionFetchOptions{UserAgent: source.SourceUserAgent, FallbackEnabled: source.SourceUserAgentFallback})
	if err != nil {
		proxyAPIError(w, 502, "subscription fetch failed")
		return
	}
	content, _ := response["content"].(string)
	payload, ok := parseClashPayload(content)
	if !ok {
		proxyAPIError(w, 502, "invalid subscription")
		return
	}
	nodes, _ := payload.([]any)
	if m := toStringMap(payload); m != nil {
		for _, k := range []string{"proxies", "proxy", "Proxy"} {
			if arr, ok := m[k].([]any); ok {
				nodes = arr
				break
			}
		}
	}
	next := append([]BrowserProxy(nil), items...)
	stamp := time.Now().UTC().Format(time.RFC3339Nano)
	matched := map[int]bool{}
	for _, raw := range nodes {
		node := toStringMap(raw)
		name := strings.TrimSpace(getMapString(node, "name"))
		if name == "" {
			continue
		}
		if prefix := strings.TrimSpace(source.SourceNamePrefix); prefix != "" {
			name = prefix + "-" + name
		}
		idx, exists := indices[name]
		if !exists {
			continue
		}
		if matched[idx] {
			proxyAPIError(w, 409, "duplicate subscription node")
			return
		}
		text, err := yaml.Marshal([]any{node})
		if err != nil {
			proxyAPIError(w, 502, "invalid proxy node")
			return
		}
		next[idx].ProxyConfig = strings.TrimSpace(string(text))
		next[idx].SourceLastRefreshAt = stamp
		if valid, _ := proxy.ValidateProxyConfig(next[idx].ProxyConfig, next, next[idx].ProxyId); !valid {
			proxyAPIError(w, 422, "invalid subscription node or incompatible kernel")
			return
		}
		matched[idx] = true
	}
	if len(matched) == 0 {
		proxyAPIError(w, 409, "no matching proxy names")
		return
	}
	if a.applyProxyChanges(w, dao, items, next) {
		replyProxy(w, 200, proxyHTTPReply{"updated": len(matched), "retained": len(indices) - len(matched), "notImported": len(nodes) - len(matched)})
	}
}
