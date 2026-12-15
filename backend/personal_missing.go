package backend

import (
	"ant-chrome/backend/internal/browser"
	"errors"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type MissingNode struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Group     string `json:"group"`
	Since     string `json:"since"`
	Protected string `json:"protected"`
}

func (a *App) PersonalMissingNodes() ([]MissingNode, error) {
	a.proxyCatalogMu.Lock()
	defer a.proxyCatalogMu.Unlock()
	return a.missingNodes()
}
func (a *App) missingNodes() ([]MissingNode, error) {
	out := []MissingNode{}
	rows, err := a.db.GetConn().Query(`SELECT p.proxy_id,p.proxy_name,p.group_name,m.missing_since,
 CASE
 WHEN EXISTS(SELECT 1 FROM browser_profiles b WHERE b.proxy_id=p.proxy_id OR b.proxy_config=p.proxy_config OR instr(b.proxy_config,p.proxy_id)>0 OR (b.proxy_bind_name=p.proxy_name AND b.proxy_bind_source_id=p.source_id)) THEN '实例或回收站引用'
 WHEN EXISTS(SELECT 1 FROM personal_proxy_sets s, json_each(s.members) j WHERE j.value=p.proxy_id) THEN '虚拟组引用'
 WHEN EXISTS(SELECT 1 FROM browser_proxies o WHERE o.proxy_id!=p.proxy_id AND instr(o.proxy_config,p.proxy_id)>0) THEN '代理链引用'
 WHEN p.proxy_id='__direct__' OR lower(p.proxy_config)='direct://' THEN '内置节点'
 ELSE '' END
 FROM browser_proxies p INNER JOIN personal_missing_proxies m ON m.proxy_id=p.proxy_id AND m.source_id=p.source_id
 WHERE p.source_id<>'' AND p.source_url<>'' ORDER BY m.missing_since,p.sort_order`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n MissingNode
		if err = rows.Scan(&n.ID, &n.Name, &n.Group, &n.Since, &n.Protected); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if len(out) > 0 {
		for _, s := range a.existingProxyGatewayStatuses() {
			for i, n := range out {
				if n.ID == s.CurrentRouteID {
					out[i].Protected = "正在使用"
				}
			}
		}
	}
	return out, nil
}

func (a *App) PersonalCleanMissing(selection []MissingNode) (int, error) {
	if !a.maintenanceMu.TryLock() {
		return 0, errMaintenance
	}
	defer a.maintenanceMu.Unlock()
	a.proxyCatalogMu.Lock()
	defer a.proxyCatalogMu.Unlock()
	if len(selection) == 0 {
		return 0, errors.New("没有选中的节点")
	}
	dao, ok := a.browserMgr.ProxyDAO.(*browser.SQLiteProxyDAO)
	if !ok {
		return 0, errors.New("需要本地数据库")
	}
	current, err := a.missingNodes()
	if err != nil {
		return 0, err
	}
	eligible := map[string]MissingNode{}
	for _, n := range current {
		if n.Protected == "" {
			eligible[n.ID] = n
		}
	}
	remove := map[string]bool{}
	for _, n := range selection {
		if n.ID == "" || eligible[n.ID] != n || remove[n.ID] {
			return 0, errors.New("列表已变化或有引用，请重新预览")
		}
		remove[n.ID] = true
	}
	before, err := dao.List()
	if err != nil {
		return 0, err
	}
	after := make([]BrowserProxy, 0, len(before))
	for _, p := range before {
		if !remove[p.ProxyId] {
			after = append(after, p)
		}
	}
	if len(before)-len(after) != len(remove) {
		return 0, browser.ErrProxyConflict
	}
	if err = a.db.Snapshot(a.resolveAppPath("backups/upgrades/before-proxy-clean-" + uuid.NewString() + ".db")); err != nil {
		return 0, err
	}
	if err = dao.ApplyCatalog(before, after, true); err != nil {
		return 0, err
	}
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "proxy:catalog:changed")
	}
	a.emitProxyChoices()
	a.notify("proxy", "success", "已清理所选订阅节点", "清理前的数据库快照保存在 backups/upgrades。", proxyPoolDest)
	return len(remove), nil
}
