package backend

import (
	"ant-chrome/backend/internal/browser"
	"testing"
)

func TestProfileWriteIsolation(t *testing.T) {
	a, _ := testProxyServer(t)
	m := a.browserMgr
	m.InitData()
	db := a.db.GetConn()
	for _, id := range []string{"a", "b"} {
		p := &browser.Profile{ProfileId: id, ProfileName: id, UserDataDir: id, CoreId: "default", Tags: []string{"old"}}
		if err := m.ProfileDAO.Upsert(p); err != nil {
			t.Fatal(err)
		}
		m.Profiles[id] = p
	}
	if _, err := db.Exec(`CREATE TRIGGER fail_b BEFORE UPDATE ON browser_profiles WHEN new.profile_id='b' BEGIN SELECT RAISE(ABORT,'intentional failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, err := m.SetKeywords("a", []string{"one"}); err != nil {
		t.Fatal("single row should not touch b", err)
	}
	if _, err := m.SetKeywords("b", []string{"two"}); err == nil || len(m.Profiles["b"].Keywords) > 0 {
		t.Fatal("memory diverged")
	}
	if err := a.BrowserProfileBatchSetTags([]string{"a", "b"}, []string{"new"}, true); err == nil {
		t.Fatal("transaction failure expected")
	}
	for id, p := range m.Profiles {
		stored, err := m.ProfileDAO.GetById(id)
		if err != nil || stored.Tags[0] != "old" || p.Tags[0] != "old" {
			t.Fatal("tag batch not rolled back", err)
		}
	}
	m.Profiles["a"].Running = true
	if err := m.Delete("a"); err == nil {
		t.Fatal("deleted running profile")
	}
	if _, err := db.Exec("INSERT INTO browser_cores(core_id,core_name,core_path) VALUES('default','core','local')"); err != nil {
		t.Fatal(err)
	}
	if err := browser.NewSQLiteCoreDAO(db).Delete("default"); err == nil {
		t.Fatal("deleted referenced core")
	}
}
