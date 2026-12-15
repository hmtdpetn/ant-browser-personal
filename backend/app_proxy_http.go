package backend

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"

	"ant-chrome/backend/internal/browser"
	"ant-chrome/backend/internal/proxy"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type proxyHTTPReply map[string]any

func replyProxy(w http.ResponseWriter, status int, body proxyHTTPReply) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	body["ok"] = status >= 200 && status < 300
	_ = json.NewEncoder(w).Encode(body)
}

func proxyAPIError(w http.ResponseWriter, status int, msg string) {
	replyProxy(w, status, proxyHTTPReply{"error": msg})
}

// Allowlist only. Raw node strings and subscription URLs can contain credentials.
func publicProxy(p BrowserProxy) proxyHTTPReply {
	return proxyHTTPReply{
		"proxyId": p.ProxyId, "proxyName": p.ProxyName, "groupId": p.GroupId, "groupName": p.GroupName,
		"sourceId": p.SourceID, "preferredKernel": p.PreferredKernel, "protocol": proxy.DetectProxyProtocol(p.ProxyConfig),
		"lastTestedAt": p.LastTestedAt, "lastLatencyMs": p.LastLatencyMs, "lastTestOk": p.LastTestOk,
	}
}

func readProxyJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" {
		proxyAPIError(w, 415, "application/json required")
		return false
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	d.DisallowUnknownFields()
	if d.Decode(dst) != nil || d.Decode(new(any)) != io.EOF {
		proxyAPIError(w, 400, "invalid JSON request")
		return false
	}
	return true
}

type proxyEdit struct {
	Name   *string `json:"proxyName"`
	Config *string `json:"proxyConfig"`
	Kernel *string `json:"preferredKernel"`
	Group  *string `json:"groupId"`
}

func (a *App) proxyAPIHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, _, err := net.SplitHostPort(r.Host)
		if err != nil {
			host = r.Host
		}
		if (host != "127.0.0.1" && host != "localhost") || r.Header.Get("Origin") != "" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			proxyAPIError(w, 403, "local scripts only")
			return
		}
		if a.browserMgr == nil || a.browserMgr.ProxyDAO == nil {
			proxyAPIError(w, 503, "proxy catalog unavailable")
			return
		}
		dao, ok := a.browserMgr.ProxyDAO.(*browser.SQLiteProxyDAO)
		if !ok {
			proxyAPIError(w, 503, "persistent proxy catalog unavailable")
			return
		}
		items, err := dao.List()
		if err != nil {
			proxyAPIError(w, 503, "cannot read catalog")
			return
		}
		parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/"), "/")
		if len(parts) == 2 && parts[1] == "" {
			parts = parts[:1]
		}
		if parts[0] == "proxy-subscriptions" {
			if len(parts) != 3 || parts[1] == "" || parts[2] != "refresh" {
				proxyAPIError(w, 404, "unknown route")
				return
			}
			if r.Method != "POST" {
				proxyAPIError(w, 405, "POST required")
				return
			}
			a.refreshProxySource(w, r, dao, items, parts[1])
			return
		}
		if len(parts) > 2 || parts[0] != "proxies" {
			proxyAPIError(w, 404, "unknown route")
			return
		}
		if len(parts) == 2 && parts[1] == "speed-test" {
			if r.Method != "POST" {
				proxyAPIError(w, 405, "POST required")
				return
			}
			a.proxyAPISpeed(w, r, items)
			return
		}
		idx := -1
		if len(parts) == 2 {
			for i, p := range items {
				if p.ProxyId == parts[1] {
					idx = i
					break
				}
			}
			if idx < 0 {
				proxyAPIError(w, 404, "proxy not found")
				return
			}
		}
		if r.Method == "GET" {
			if idx >= 0 {
				replyProxy(w, 200, proxyHTTPReply{"item": publicProxy(items[idx])})
				return
			}
			group := r.URL.Query().Get("groupId")
			rows := make([]proxyHTTPReply, 0, len(items))
			for _, p := range items {
				if group == "" || p.GroupId == group {
					rows = append(rows, publicProxy(p))
				}
			}
			replyProxy(w, 200, proxyHTTPReply{"items": rows, "count": len(rows)})
			return
		}
		if idx >= 0 && (items[idx].ProxyId == "__direct__" || strings.EqualFold(items[idx].ProxyConfig, "direct://")) {
			proxyAPIError(w, 409, "built-in direct entry is protected")
			return
		}
		next := append([]BrowserProxy(nil), items...)
		if r.Method == "DELETE" && idx >= 0 {
			next = append(next[:idx], next[idx+1:]...)
			if a.applyProxyChanges(w, dao, items, next) {
				replyProxy(w, 200, proxyHTTPReply{"deleted": true})
			}
			return
		}
		if !(r.Method == "POST" && idx < 0 || r.Method == "PUT" && idx >= 0) {
			proxyAPIError(w, 405, "method not allowed")
			return
		}
		var edit proxyEdit
		if !readProxyJSON(w, r, &edit) {
			return
		}
		if edit == (proxyEdit{}) {
			proxyAPIError(w, 400, "no fields to edit")
			return
		}
		var node BrowserProxy
		status := 200
		if idx < 0 {
			node.ProxyId = generateUUID()
			for _, item := range items {
				if item.SortOrder >= node.SortOrder {
					node.SortOrder = item.SortOrder + 1
				}
			}
			node.LastLatencyMs = -1
			status = 201
		} else {
			node = items[idx]
		}
		if edit.Name != nil {
			node.ProxyName = strings.TrimSpace(*edit.Name)
		}
		if edit.Config != nil {
			node.ProxyConfig = strings.TrimSpace(*edit.Config)
		}
		if edit.Kernel != nil {
			node.PreferredKernel = proxy.NormalizePreferredKernel(*edit.Kernel)
		}
		if edit.Group != nil {
			node.GroupId = strings.TrimSpace(*edit.Group)
			node.GroupName = ""
			if node.GroupId != "" {
				g, err := a.browserMgr.ProxyGroupDAO.GetByID(node.GroupId)
				if err != nil {
					proxyAPIError(w, 404, "unknown proxy group")
					return
				}
				node.GroupName = g.GroupName
			}
		}
		if node.ProxyName == "" || node.ProxyConfig == "" || strings.EqualFold(node.ProxyConfig, "direct://") {
			proxyAPIError(w, 400, "proxyName and a non-direct proxyConfig required")
			return
		}
		if idx < 0 {
			next = append(next, node)
		} else {
			if items[idx].ProxyConfig != node.ProxyConfig || items[idx].PreferredKernel != node.PreferredKernel {
				node.LastLatencyMs = -1
				node.LastTestOk = false
				node.LastTestedAt = ""
			}
			next[idx] = node
		}
		if ok, _ := proxy.ValidateProxyConfig(node.ProxyConfig, next, node.ProxyId); !ok {
			proxyAPIError(w, 400, "invalid proxy or incompatible kernel")
			return
		}
		if a.applyProxyChanges(w, dao, items, next) {
			replyProxy(w, status, proxyHTTPReply{"item": publicProxy(node)})
		}
	})
}

func (a *App) applyProxyChanges(w http.ResponseWriter, dao *browser.SQLiteProxyDAO, items, next []BrowserProxy) bool {
	a.proxyCatalogMu.Lock()
	defer a.proxyCatalogMu.Unlock()
	if err := dao.ApplyCatalog(items, next, true); err != nil {
		if errors.Is(err, browser.ErrProxyConflict) || errors.Is(err, browser.ErrProxyInUse) {
			proxyAPIError(w, 409, err.Error())
		} else {
			proxyAPIError(w, 500, "proxy update rolled back")
		}
		return false
	}
	a.reconcileProfileProxyBindings()
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "proxy:catalog:changed")
	}
	return true
}

func (a *App) proxyAPISpeed(w http.ResponseWriter, r *http.Request, items []BrowserProxy) {
	var req struct {
		ProxyIDs    []string `json:"proxyIds"`
		GroupID     string   `json:"groupId"`
		Concurrency int      `json:"concurrency"`
	}
	if !readProxyJSON(w, r, &req) {
		return
	}
	if (len(req.ProxyIDs) > 0) == (req.GroupID != "") || req.Concurrency < 0 || req.Concurrency > 10 {
		proxyAPIError(w, 400, "select proxyIds or groupId, concurrency 0-10")
		return
	}
	valid := map[string]bool{}
	for _, p := range items {
		if strings.EqualFold(p.ProxyConfig, "direct://") {
			continue
		}
		valid[p.ProxyId] = true
		if req.GroupID != "" && p.GroupId == req.GroupID {
			req.ProxyIDs = append(req.ProxyIDs, p.ProxyId)
		}
	}
	if len(req.ProxyIDs) == 0 || len(req.ProxyIDs) > 200 {
		proxyAPIError(w, 400, "select 1-200 proxies")
		return
	}
	for _, id := range req.ProxyIDs {
		if !valid[id] {
			proxyAPIError(w, 400, "unknown, duplicate or direct proxy")
			return
		}
		delete(valid, id)
	}
	if !a.proxyProbeMu.TryLock() {
		proxyAPIError(w, 429, "proxy test already running")
		return
	}
	defer a.proxyProbeMu.Unlock()
	results := a.BrowserProxyBatchTestSpeed(req.ProxyIDs, req.Concurrency)
	passed := 0
	for i, v := range results {
		if v.Ok {
			passed++
			continue
		}
		// Never echo lower-level network errors containing endpoints or credentials.
		msg := strings.ToLower(v.Error)
		switch {
		case strings.Contains(msg, "timeout") || strings.Contains(msg, "超时") || strings.Contains(msg, "deadline"):
			results[i].Error = "timeout"
		case strings.Contains(msg, "tls") || strings.Contains(msg, "certificate"):
			results[i].Error = "tls"
		case strings.Contains(msg, "不支持") || strings.Contains(msg, "内核") || strings.Contains(msg, "启动失败"):
			results[i].Error = "kernel"
		default:
			results[i].Error = "probe_failed"
		}
	}
	replyProxy(w, 200, proxyHTTPReply{"count": len(results), "passed": passed, "items": results})
}
