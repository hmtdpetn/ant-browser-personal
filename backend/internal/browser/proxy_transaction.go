package browser

import (
	"errors"
	"strings"
)

var ErrProxyConflict = errors.New("代理列表已更改，请重新读取")
var ErrProxyInUse = errors.New("代理仍被实例或代理链引用")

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
		if old[p.ProxyId] == catalogRecord(p) {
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
		if _, err = tx.Exec("DELETE FROM browser_proxies WHERE proxy_id=?", id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
