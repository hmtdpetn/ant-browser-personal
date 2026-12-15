package browser

import (
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// No scope row means the exact v2.3 rules. Assigning a scope to one plugin
// must not freeze inherited defaults or rewrite assignments for other plugins.
const scopeJoin = ` LEFT JOIN personal_extension_scopes s ON s.extension_id=e.extension_id
 LEFT JOIN browser_profile_extension_settings b ON b.profile_id=p.profile_id
 LEFT JOIN browser_profile_extensions m ON m.profile_id=p.profile_id AND m.extension_id=e.extension_id `
const scopeSelected = ` CASE s.mode WHEN 'all' THEN 1
 WHEN 'only' THEN EXISTS(SELECT 1 FROM json_each(s.profiles) WHERE value=p.profile_id)
 WHEN 'except' THEN NOT EXISTS(SELECT 1 FROM json_each(s.profiles) WHERE value=p.profile_id)
 ELSE CASE WHEN coalesce(b.configured,0)=1 THEN coalesce(m.enabled,0) ELSE e.enabled END END `

type ExtensionScope struct {
	ExtensionID string   `json:"extensionId"`
	Mode        string   `json:"mode"`
	Profiles    []string `json:"profiles"`
	Assigned    []string `json:"assigned"`
}

func (d *SQLiteExtensionDAO) Scopes() ([]ExtensionScope, error) {
	tx, err := d.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT e.extension_id,coalesce(s.mode,'legacy'),coalesce(s.profiles,'[]') FROM browser_extensions e LEFT JOIN personal_extension_scopes s USING(extension_id) ORDER BY e.rowid`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ExtensionScope{}
	idx := map[string]int{}
	for rows.Next() {
		s := ExtensionScope{Assigned: []string{}}
		var raw string
		if err = rows.Scan(&s.ExtensionID, &s.Mode, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal([]byte(raw), &s.Profiles); err != nil {
			return nil, err
		}
		idx[s.ExtensionID] = len(list)
		list = append(list, s)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = tx.Query("SELECT e.extension_id,p.profile_id FROM browser_profiles p CROSS JOIN browser_extensions e " + scopeJoin + " WHERE p.deleted_at='' AND " + scopeSelected + " ORDER BY p.rowid")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var e, id string
		if err = rows.Scan(&e, &id); err != nil {
			return nil, err
		}
		i := idx[e]
		list[i].Assigned = append(list[i].Assigned, id)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return list, tx.Commit()
}
func (d *SQLiteExtensionDAO) SaveScope(id, mode string, profiles []string) error {
	if mode != "only" && mode != "except" && mode != "all" {
		return errors.New("请选择插件的适用范围")
	}
	id = strings.TrimSpace(id)
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var count int
	if err = tx.QueryRow("SELECT count(*) FROM browser_extensions WHERE extension_id=?", id).Scan(&count); err != nil || count != 1 {
		return errors.New("插件不存在")
	}
	ids := normalizeExtensionIDs(profiles)
	if mode == "all" {
		ids = []string{}
	}
	b, _ := json.Marshal(ids)
	err = tx.QueryRow("SELECT count(*) FROM browser_profiles WHERE deleted_at='' AND profile_id IN (SELECT value FROM json_each(?))", string(b)).Scan(&count)
	if err != nil {
		return err
	}
	if count != len(ids) {
		return errors.New("部分实例已变化，请重新选择")
	}
	// Keep explicit choices for profiles currently in trash when saving in the same mode.
	if mode != "all" {
		rows, e := tx.Query(`SELECT p.profile_id FROM browser_profiles p,personal_extension_scopes s,json_each(s.profiles) j WHERE p.profile_id=j.value AND p.deleted_at<>'' AND s.extension_id=? AND s.mode=?`, id, mode)
		if e != nil {
			return e
		}
		defer rows.Close()
		for rows.Next() {
			var pid string
			if e = rows.Scan(&pid); e != nil {
				return e
			}
			ids = append(ids, pid)
		}
		if e = rows.Err(); e != nil {
			return e
		}
	}
	if err = putScope(tx, id, mode, ids); err != nil {
		return err
	}
	return tx.Commit()
}
func putScope(tx *sql.Tx, id, mode string, profiles []string) error {
	raw, err := json.Marshal(profiles)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO personal_extension_scopes(extension_id,mode,profiles) VALUES(?,?,?) ON CONFLICT(extension_id) DO UPDATE SET mode=excluded.mode,profiles=excluded.profiles`, id, mode, string(raw))
	return err
}

// Editing one browser is equivalent to adding or removing just its membership.
func syncScopedMembership(tx *sql.Tx, profileID string, ids []string) error {
	rows, err := tx.Query("SELECT extension_id,mode,profiles FROM personal_extension_scopes")
	if err != nil {
		return err
	}
	defer rows.Close()
	var changes []ExtensionScope
	for rows.Next() {
		var s ExtensionScope
		var raw string
		if err = rows.Scan(&s.ExtensionID, &s.Mode, &raw); err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(raw), &s.Profiles); err != nil {
			return err
		}
		selected := slices.Contains(ids, s.ExtensionID)
		if s.Mode == "all" && selected {
			continue
		}
		if s.Mode == "all" {
			s.Mode = "except"
		}
		wantMember := selected == (s.Mode == "only")
		pos := slices.Index(s.Profiles, profileID)
		if (pos >= 0) == wantMember {
			continue
		}
		if pos < 0 {
			s.Profiles = append(s.Profiles, profileID)
		} else {
			s.Profiles = slices.Delete(s.Profiles, pos, pos+1)
		}
		changes = append(changes, s)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	for _, s := range changes {
		if err = putScope(tx, s.ExtensionID, s.Mode, s.Profiles); err != nil {
			return err
		}
	}
	return nil
}
