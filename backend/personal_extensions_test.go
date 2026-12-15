package backend

import (
	"ant-chrome/backend/internal/browser"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestScopesKeepLegacyAndOtherExtensions(t *testing.T) {
	a := backupFixture(t)
	m := a.browserMgr
	dao := browser.NewSQLiteExtensionDAO(a.db.GetConn())
	m.ExtensionDAO = dao
	for _, id := range []string{"x", "y"} {
		dir := a.resolveAppPath("data/extensions/" + id)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := dao.Upsert(browser.Extension{ExtensionID: id, Name: id, InstallDir: dir, Enabled: true}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(profile string, want ...string) {
		t.Helper()
		dirs := m.EnabledExtensionDirsForProfile(profile)
		for i, p := range dirs {
			dirs[i] = filepath.Base(p)
		}
		slices.Sort(dirs)
		if !slices.Equal(want, dirs) {
			t.Fatalf("%s wanted %v, loaded %v", profile, want, dirs)
		}
	}
	if _, err := dao.SetProfileSettings("a", []string{"x"}, true); err != nil {
		t.Fatal(err)
	}
	check("a", "x")
	check("b", "x", "y")
	scopes, err := a.PersonalExtensionScopes()
	if err != nil || len(scopes) != 2 || scopes[0].Mode != "legacy" || len(scopes[1].Assigned) != 1 {
		t.Fatal(scopes, err)
	}
	if err = a.PersonalExtensionAssign("x", "only", []string{"a"}); err != nil {
		t.Fatal(err)
	}
	check("a", "x")
	check("b", "y")
	if err = a.PersonalExtensionAssign("x", "except", []string{"a"}); err != nil {
		t.Fatal(err)
	}
	check("a")
	check("b", "x", "y")
	if err = a.PersonalExtensionAssign("x", "all", nil); err != nil {
		t.Fatal(err)
	}
	check("a", "x")
	check("b", "x", "y")
	if _, err = dao.SetProfileSettings("b", []string{"y"}, true); err != nil {
		t.Fatal(err)
	}
	check("b", "y")
	check("a", "x")
	if err = a.PersonalExtensionAssign("x", "only", []string{"missing"}); err == nil {
		t.Fatal("changed invalid assignments")
	}
	check("b", "y")
	check("a", "x")
	if err = dao.SetEnabled("x", false); err != nil {
		t.Fatal(err)
	}
	check("a")
	check("b", "y")
	if err = dao.SetEnabled("x", true); err != nil {
		t.Fatal(err)
	}
	check("a", "x")
	check("b", "y")
	if err = dao.Delete("x"); err != nil {
		t.Fatal(err)
	}
	scopes, err = a.PersonalExtensionScopes()
	if err != nil || len(scopes) != 1 {
		t.Fatal(scopes, err)
	}
	check("a")
	check("b", "y")
}
