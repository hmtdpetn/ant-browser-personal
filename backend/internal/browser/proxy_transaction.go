package browser

import (
	"errors"
	"strings"
)

var ErrProxyConflict = errors.New("代理列表已更改，请重新读取")
var ErrProxyInUse = errors.New("代理仍被实例、回收站、虚拟组或代理链引用")

func catalogRecord(p Proxy) Proxy {
	p.LastLatencyMs = 0
	p.LastTestOk = false
	p.LastTestedAt = ""
	p.LastIPHealthJSON = ""
	return p
}

// ApplyCatalog applies just the diff. A concurrent UI edit or a failed
// subscription import cannot leave a partly replaced proxy table.
func (d *SQLiteProxyDAO) ApplyCatalog(before, after []Proxy, protectBindings bool) error {
	return d.applyCatalog(before, after, protectBindings, "", nil, "")
}

func (d *SQLiteProxyDAO) ApplySubscription(before, after []Proxy, source string, present map[string]bool, stamp string) error {
	if len(present) == 0 || source == "" || stamp == "" {
		return ErrProxyConflict
	}
	return d.applyCatalog(before, after, true, source, present, stamp)
}

func (d *SQLiteProxyDAO) applyCatalog(before, after []Proxy, protectBindings bool, source string, present map[string]bool, stamp string) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	current, err := listProxies(tx)
	if err != nil {
		return err
	}
	old := make(map[string]Proxy, len(before))
	for _, p := range before {
		old[p.ProxyId] = catalogRecord(p)
	}
	if len(old) != len(current) {
		return ErrProxyConflict
	}
	for _, p := range current {
		if prev, ok := old[p.ProxyId]; !ok || prev != catalogRecord(p) {
			return ErrProxyConflict
		}
	}
	keep := make(map[string]bool, len(after))
	for _, p := range after {
		if p.ProxyId == "" || keep[p.ProxyId] {
			return ErrProxyConflict
		}
		keep[p.ProxyId] = true
		prev, exists := old[p.ProxyId]
		if exists && (prev.SourceID != p.SourceID || prev.SourceURL != p.SourceURL || prev.ProxyName != p.ProxyName || prev.ProxyConfig != p.ProxyConfig) {
			if _, err = tx.Exec("DELETE FROM personal_missing_proxies WHERE proxy_id=?", p.ProxyId); err != nil {
				return err
			}
		}
		if prev == catalogRecord(p) {
			continue
		}
		if p.GroupId != "" {
			var groupName string
			if err = tx.QueryRow("SELECT group_name FROM browser_proxy_groups WHERE group_id=?", p.GroupId).Scan(&groupName); err != nil || groupName != p.GroupName {
				return ErrProxyConflict
			}
		}
		if err = upsertProxy(tx, p); err != nil {
			return err
		}
	}
	for id, p := range old {
		if keep[id] {
			continue
		}
		var used int
		if err = tx.QueryRow("SELECT count(*) FROM personal_proxy_sets s, json_each(s.members) m WHERE m.value=?", id).Scan(&used); err != nil {
			return err
		}
		if used != 0 {
			return ErrProxyInUse
		}
		if protectBindings {
			if strings.EqualFold(p.ProxyConfig, "direct://") || id == "__direct__" {
				return ErrProxyInUse
			}
			var n int
			if err = tx.QueryRow("SELECT count(*) FROM browser_profiles WHERE proxy_id=? OR proxy_config=? OR instr(proxy_config,?)>0 OR (proxy_bind_name=? AND proxy_bind_source_id<>'' AND proxy_bind_source_id=?)", id, p.ProxyConfig, id, p.ProxyName, p.SourceID).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return ErrProxyInUse
			}
			for _, other := range after {
				if strings.Contains(other.ProxyConfig, id) {
					return ErrProxyInUse
				}
			}
		}
		if _, err = tx.Exec("DELETE FROM personal_missing_proxies WHERE proxy_id=?", id); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM browser_proxies WHERE proxy_id=?", id); err != nil {
			return err
		}
	}
	if source != "" {
		for _, p := range before {
			if p.SourceID != source {
				continue
			}
			if !keep[p.ProxyId] {
				return ErrProxyConflict
			}
			if present[p.ProxyId] {
				_, err = tx.Exec("DELETE FROM personal_missing_proxies WHERE proxy_id=?", p.ProxyId)
			} else {
				_, err = tx.Exec("INSERT OR IGNORE INTO personal_missing_proxies(proxy_id,source_id,missing_since) VALUES(?,?,?)", p.ProxyId, source, stamp)
			}
			if err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
