package backend

import (
	"errors"
	"github.com/wailsapp/wails/v2/pkg/runtime"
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
	result, code, err := a.refreshStoredSubscription(dao, items, id, nil, false, false, 0)
	if err != nil {
		proxyAPIError(w, code, err.Error())
		return
	}
	replyProxy(w, 200, proxyHTTPReply{"updated": result.Updated, "retained": result.Retained, "notImported": result.NotImported})
}

type SubscriptionRefresh struct {
	Updated     int `json:"updated"`
	Retained    int `json:"retained"`
	Added       int `json:"added"`
	NotImported int `json:"notImported"`
}

func (a *App) PersonalRefreshSource(id string, ignored []string, auto bool, interval int) (SubscriptionRefresh, error) {
	dao, ok := a.browserMgr.ProxyDAO.(*browser.SQLiteProxyDAO)
	if !ok {
		return SubscriptionRefresh{}, errors.New("订阅管理需要本地数据库")
	}
	items, err := dao.List()
	if err != nil {
		return SubscriptionRefresh{}, err
	}
	result, _, err := a.refreshStoredSubscription(dao, items, id, ignored, true, auto, interval)
	return result, err
}

// UI and API use exactly the same conservative merge. No matching by country,
// approximate names, test outcomes or server/IP. The API never imports new IDs.
func (a *App) refreshStoredSubscription(dao *browser.SQLiteProxyDAO, items []BrowserProxy, id string, ignored []string, desktop, auto bool, interval int) (SubscriptionRefresh, int, error) {
	fail := func(code int, msg string) (SubscriptionRefresh, int, error) {
		return SubscriptionRefresh{}, code, errors.New(msg)
	}
	indices := map[string]int{}
	var source BrowserProxy
	if strings.TrimSpace(id) == "" {
		return fail(404, "订阅不存在")
	}
	for i, p := range items {
		if p.SourceID != id {
			continue
		}
		if _, dup := indices[p.ProxyName]; dup || len(indices) > 0 && (source.SourceURL != p.SourceURL || source.SourceNamePrefix != p.SourceNamePrefix) {
			return fail(409, "订阅来源或节点名称重复，已保留原列表")
		}
		indices[p.ProxyName] = i
		if source.SourceURL == "" {
			source = p
		}
	}
	if source.SourceURL == "" {
		return fail(404, "订阅不存在")
	}
	response, err := a.browserProxyFetchClashByURL(source.SourceURL, ClashSubscriptionFetchOptions{UserAgent: source.SourceUserAgent, FallbackEnabled: source.SourceUserAgentFallback})
	if err != nil {
		return fail(502, "订阅读取失败，已保留原列表")
	}
	content, _ := response["content"].(string)
	payload, ok := parseClashPayload(content)
	if !ok {
		return fail(502, "订阅格式不完整，已保留原列表")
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
	matched := map[string]bool{}
	names := map[string]bool{}
	skip := map[string]bool{}
	for _, n := range ignored {
		skip[strings.TrimSpace(n)] = true
	}
	added := 0
	for _, raw := range nodes {
		node := toStringMap(raw)
		name := strings.TrimSpace(getMapString(node, "name"))
		if name == "" || strings.TrimSpace(getMapString(node, "type")) == "" {
			return fail(502, "订阅节点不完整，已保留原列表")
		}
		if prefix := strings.TrimSpace(source.SourceNamePrefix); prefix != "" {
			name = prefix + "-" + name
		}
		if names[name] {
			return fail(409, "订阅包含同名节点，已保留原列表")
		}
		names[name] = true
		idx, exists := indices[name]
		if !exists && (!desktop || skip[name]) {
			continue
		}
		text, e := yaml.Marshal([]any{node})
		if e != nil {
			return fail(502, "无法读取订阅节点")
		}
		if !exists {
			idx = len(next)
			next = append(next, BrowserProxy{ProxyId: generateUUID(), ProxyName: name, GroupId: source.GroupId, GroupName: source.GroupName, SourceID: id, SourceURL: source.SourceURL, SourceNamePrefix: source.SourceNamePrefix, SourceUserAgent: source.SourceUserAgent, SourceUserAgentFallback: source.SourceUserAgentFallback, DnsServers: source.DnsServers, SortOrder: idx})
			added++
		} else {
			matched[next[idx].ProxyId] = true
		}
		next[idx].ProxyConfig = strings.TrimSpace(string(text))
		next[idx].SourceLastRefreshAt = stamp
		if desktop {
			next[idx].SourceAutoRefresh = auto
			next[idx].SourceRefreshIntervalM = max(1, min(1440, interval))
		}
		if valid, _ := proxy.ValidateProxyConfig(next[idx].ProxyConfig, next, next[idx].ProxyId); !valid {
			return fail(422, "订阅含无效节点或不兼容的连接器，原列表未修改")
		}
	}
	if len(matched) == 0 {
		return fail(409, "没有精确同名节点，原列表未修改，请检查订阅或重新导入")
	}
	a.proxyCatalogMu.Lock()
	defer a.proxyCatalogMu.Unlock()
	if err = dao.ApplySubscription(items, next, id, matched, stamp); err != nil {
		return fail(409, "订阅或分组已变化，本次更新已回滚，请刷新重试")
	}
	a.reconcileProfileProxyBindings()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "proxy:catalog:changed")
	}
	a.emitProxyChoices()
	result := SubscriptionRefresh{Updated: len(matched), Retained: len(indices) - len(matched), Added: added, NotImported: len(nodes) - len(matched) - added}
	return result, 200, nil
}
