package backend

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"ant-chrome/backend/internal/gateway"
	"github.com/google/uuid"
)

type ProxySet struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Members []string `json:"members"`
}
type ProxyPolicy struct {
	ProfileID   string `json:"profileId"`
	SetID       string `json:"setId"`
	Mode        string `json:"mode"`
	PreferredID string `json:"preferredId"`
	Failover    bool   `json:"failover"`
}
type ProxyChoices struct {
	Active   map[string]string `json:"active"`
	Sets     []ProxySet        `json:"sets"`
	Policies []ProxyPolicy     `json:"policies"`
	Missing  []string          `json:"missing"`
}

func (a *App) PersonalProxyChoices() (ProxyChoices, error) {
	out := ProxyChoices{Sets: []ProxySet{}, Policies: []ProxyPolicy{}, Missing: []string{}}
	if a.db == nil {
		return out, errors.New("数据库未就绪")
	}
	tx, err := a.db.GetConn().Begin()
	if err != nil {
		return out, err
	}
	defer tx.Rollback()
	rows, err := tx.Query("SELECT id,name,members FROM personal_proxy_sets ORDER BY rowid")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var s ProxySet
		var encoded string
		if err = rows.Scan(&s.ID, &s.Name, &encoded); err != nil {
			return out, err
		}
		if err = json.Unmarshal([]byte(encoded), &s.Members); err != nil {
			return out, err
		}
		out.Sets = append(out.Sets, s)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows, err = tx.Query("SELECT profile_id,set_id,mode,preferred_id,failover FROM personal_proxy_policy ORDER BY profile_id")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var p ProxyPolicy
		if err = rows.Scan(&p.ProfileID, &p.SetID, &p.Mode, &p.PreferredID, &p.Failover); err != nil {
			return out, err
		}
		out.Policies = append(out.Policies, p)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	rows, err = tx.Query("SELECT proxy_id FROM personal_missing_proxies ORDER BY proxy_id")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			return out, err
		}
		out.Missing = append(out.Missing, id)
	}
	if err = rows.Err(); err != nil {
		return out, err
	}
	if err = tx.Commit(); err != nil {
		return out, err
	}
	out.Active = map[string]string{}
	if len(out.Policies) > 0 {
		for _, s := range a.existingProxyGatewayStatuses() {
			if s.BrowserPID > 0 {
				out.Active[s.ProfileID] = s.CurrentRouteID
			}
		}
	}
	return out, nil
}

func validSetNode(p BrowserProxy) bool {
	cfg := strings.TrimSpace(p.ProxyConfig)
	return p.ProxyId != "" && p.ProxyId != temporaryDirectProxyID && cfg != "" && !strings.EqualFold(cfg, "direct://")
}
func (a *App) PersonalSaveProxySet(s ProxySet) (ProxySet, error) {
	a.proxyCatalogMu.Lock()
	defer a.proxyCatalogMu.Unlock()
	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" || len([]rune(s.Name)) > 64 || len(s.Members) == 0 {
		return s, errors.New("请填写组名并至少选择一个代理节点")
	}
	catalog, err := a.browserMgr.ProxyDAO.List()
	if err != nil {
		return s, err
	}
	valid := map[string]bool{}
	for _, p := range catalog {
		valid[p.ProxyId] = validSetNode(p)
	}
	for _, id := range s.Members {
		if !valid[id] {
			return s, errors.New("包含无效、重复或直连节点，请重新选择")
		}
		delete(valid, id)
	}
	choices, err := a.PersonalProxyChoices()
	if err != nil {
		return s, err
	}
	for _, p := range choices.Policies {
		if p.SetID == s.ID && p.PreferredID != "" && !slices.Contains(s.Members, p.PreferredID) {
			return s, errors.New("有实例将该节点设为首选，请先修改该实例的策略")
		}
	}
	for _, other := range choices.Sets {
		if s.ID != other.ID && strings.EqualFold(s.Name, other.Name) {
			return s, errors.New("已有同名虚拟组")
		}
	}
	b, _ := json.Marshal(s.Members)
	if s.ID == "" {
		s.ID = uuid.NewString()
		_, err = a.db.GetConn().Exec("INSERT INTO personal_proxy_sets(id,name,members) VALUES(?,?,?)", s.ID, s.Name, string(b))
	} else {
		var res sql.Result
		res, err = a.db.GetConn().Exec("UPDATE personal_proxy_sets SET name=?,members=? WHERE id=?", s.Name, string(b), s.ID)
		if err == nil {
			if n, _ := res.RowsAffected(); n != 1 {
				return s, errors.New("虚拟组已改变，请刷新")
			}
		}
	}
	if err == nil {
		a.emitProxyChoices()
	}
	return s, err
}

func (a *App) PersonalDeleteProxySet(id string) error {
	a.proxyCatalogMu.Lock()
	defer a.proxyCatalogMu.Unlock()
	r, err := a.db.GetConn().Exec("DELETE FROM personal_proxy_sets WHERE id=? AND NOT EXISTS(SELECT 1 FROM personal_proxy_policy WHERE set_id=?)", id, id)
	if err != nil {
		return err
	}
	if n, _ := r.RowsAffected(); n != 1 {
		return errors.New("该组不存在或仍有实例使用，请先恢复固定绑定（含回收站）")
	}
	a.emitProxyChoices()
	return nil
}

// This is a separate opt-in. Merely adding nodes to a group never edits any
// profile, launches any probe, or affects a currently selected fixed proxy.
func (a *App) PersonalSaveProxyPolicy(p ProxyPolicy) error {
	a.proxyCatalogMu.Lock()
	defer a.proxyCatalogMu.Unlock()
	a.personal.routes.Lock()
	defer a.personal.routes.Unlock()
	profile := a.profileForGatewayUpdate(p.ProfileID)
	if profile == nil {
		return errors.New("实例不存在")
	}
	if p.Mode == "fixed" {
		if profile.Running {
			if _, err := a.switchProfileGateway(p.ProfileID, profile.ProxyId, profile.ProxyConfig, false); err != nil {
				return err
			}
		}
		if _, err := a.db.GetConn().Exec("DELETE FROM personal_proxy_policy WHERE profile_id=?", p.ProfileID); err != nil {
			return err
		}
		a.rememberManagedRoute(p.ProfileID, "")
		a.emitProxyChoices()
		return nil
	}
	if profile.Running {
		return errors.New("请先停止此实例再启用或更改自动策略")
	}
	if a.proxyRoutingConfig(p.ProfileID).Mode == gateway.ModeDirect {
		return errors.New("请先取消该实例的直连模式")
	}
	if p.Mode != "preferred" && p.Mode != "latency" && p.Mode != "roundRobin" {
		return errors.New("未知的选择策略")
	}
	choices, err := a.PersonalProxyChoices()
	if err != nil {
		return err
	}
	for _, s := range choices.Sets {
		if s.ID != p.SetID {
			continue
		}
		if p.Mode == "preferred" {
			if !slices.Contains(s.Members, p.PreferredID) || slices.Contains(choices.Missing, p.PreferredID) {
				return errors.New("请选择仍在订阅中的组内首选节点")
			}
		} else {
			p.PreferredID = ""
		}
		if p.Failover && len(s.Members) < 2 {
			return errors.New("自动切换至少需要两个组内节点")
		}
		_, err = a.db.GetConn().Exec(`INSERT INTO personal_proxy_policy(profile_id,set_id,mode,preferred_id,failover) VALUES(?,?,?,?,?)
   ON CONFLICT(profile_id) DO UPDATE SET set_id=excluded.set_id, mode=excluded.mode,preferred_id=excluded.preferred_id,failover=excluded.failover`, p.ProfileID, p.SetID, p.Mode, p.PreferredID, p.Failover)
		if err == nil {
			a.emitProxyChoices()
		}
		return err
	}
	return errors.New("请指定有效的虚拟组")
}

func pickSetNode(mode, preferred, cursor string, members []string, proxies []BrowserProxy, missing map[string]bool) (BrowserProxy, error) {
	usable := make(map[string]BrowserProxy, len(proxies))
	for _, n := range proxies {
		if validSetNode(n) && !missing[n.ProxyId] {
			usable[n.ProxyId] = n
		}
	}
	if mode == "preferred" {
		if n, ok := usable[preferred]; ok && slices.Contains(members, preferred) {
			return n, nil
		}
		return BrowserProxy{}, errors.New("首选节点已不在订阅或虚拟组内，未改用其他出口")
	}
	var best BrowserProxy
	offset := slices.Index(members, cursor) + 1
	for i, id := range members {
		if mode == "roundRobin" {
			id = members[(i+offset)%len(members)]
		}
		n, ok := usable[id]
		if !ok {
			continue
		}
		if mode == "roundRobin" && (n.LastTestedAt == "" || n.LastTestOk) {
			return n, nil
		}
		if mode == "latency" && n.LastTestOk && n.LastLatencyMs > 0 && (best.ProxyId == "" || n.LastLatencyMs < best.LastLatencyMs) {
			best = n
		}
	}
	if best.ProxyId == "" {
		return best, errors.New("虚拟组没有符合策略的节点，请先测速或改回固定代理。未转为直连")
	}
	return best, nil
}

// Called inside the launch lock. Select only from explicitly configured IDs.
// The per-group cursor and membership are read and updated in one transaction.
func (a *App) policyNode(id string, proxies []BrowserProxy) (BrowserProxy, bool, error) {
	var zero BrowserProxy
	if a.db == nil {
		return zero, false, nil
	}
	tx, err := a.db.GetConn().Begin()
	if err != nil {
		return zero, false, err
	}
	defer tx.Rollback()
	var p ProxyPolicy
	err = tx.QueryRow("SELECT set_id,mode,preferred_id,failover FROM personal_proxy_policy WHERE profile_id=?", id).Scan(&p.SetID, &p.Mode, &p.PreferredID, &p.Failover)
	if errors.Is(err, sql.ErrNoRows) {
		return zero, false, nil
	}
	if err != nil {
		return zero, false, err
	}
	var membersRaw, cursor string
	if err = tx.QueryRow("SELECT members,cursor_id FROM personal_proxy_sets WHERE id=?", p.SetID).Scan(&membersRaw, &cursor); err != nil {
		return zero, false, errors.New("自动策略的虚拟组不存在，启动已取消")
	}
	var members []string
	if err = json.Unmarshal([]byte(membersRaw), &members); err != nil {
		return zero, false, err
	}
	var mode string
	err = tx.QueryRow("SELECT mode FROM browser_profile_proxy_routing WHERE profile_id=?", id).Scan(&mode)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return zero, false, err
	}
	if mode == gateway.ModeDirect {
		return zero, false, errors.New("自动代理策略不能使用直连模式")
	}
	missing := map[string]bool{}
	rows, err := tx.Query("SELECT proxy_id FROM personal_missing_proxies")
	if err != nil {
		return zero, false, err
	}
	defer rows.Close()
	for rows.Next() {
		var key string
		if err = rows.Scan(&key); err != nil {
			return zero, false, err
		}
		missing[key] = true
	}
	if err = rows.Err(); err != nil {
		return zero, false, err
	}
	node, err := pickSetNode(p.Mode, p.PreferredID, cursor, members, proxies, missing)
	if err != nil {
		return zero, false, err
	}
	if p.Mode == "roundRobin" {
		if _, err = tx.Exec("UPDATE personal_proxy_sets SET cursor_id=? WHERE id=?", node.ProxyId, p.SetID); err != nil {
			return zero, false, err
		}
	}
	if err = tx.Commit(); err != nil {
		return zero, false, err
	}
	return node, true, nil
}
