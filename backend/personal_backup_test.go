package backend

import (
	"ant-chrome/backend/internal/browser"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func backupFixture(t *testing.T) *App {
	t.Helper()
	a, _ := testProxyServer(t)
	a.browserMgr.InitData()
	if err := a.config.Save(a.resolveAppPath("config.yaml")); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "b"} {
		p := &browser.Profile{ProfileId: id, ProfileName: "实例" + id, UserDataDir: id, CoreId: "default"}
		if err := a.browserMgr.ProfileDAO.Upsert(p); err != nil {
			t.Fatal(err)
		}
		a.browserMgr.Profiles[id] = p
		dir := a.browserMgr.ResolveUserDataDir(p)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "sample"), []byte("original "+id), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return a
}
func assertSample(t *testing.T, path, want string) {
	t.Helper()
	v, err := os.ReadFile(path)
	if err != nil || string(v) != want {
		t.Fatalf("%s: %q, want %q, %v", path, v, want, err)
	}
}
func TestBackupSelection(t *testing.T) {
	a := backupFixture(t)
	rec, err := a.LocalBackupCreate("profiles", []string{"a"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.LocalBackupVerify(rec.ID); err != nil {
		t.Fatal(err)
	}
	p, err := a.LocalBackupPreview(rec.ID)
	if err != nil || len(p.Rows) != 1 || p.CanRestoreAll || !p.Rows[0].CanReplace {
		t.Fatal(p, err)
	}
	path := a.resolveAppPath("data/a/sample")
	os.WriteFile(path, []byte("new"), 0600)
	if _, err = a.LocalBackupRestore(rec.ID, p.Token, false, []LocalRestoreChoice{{"a", "copy", "重命名"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = a.LocalBackupRestore(rec.ID, p.Token, false, []LocalRestoreChoice{{"a", "replace", ""}}); err == nil {
		t.Fatal("stale preview accepted")
	}
	p, err = a.LocalBackupPreview(rec.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = a.LocalBackupRestore(rec.ID, p.Token, false, []LocalRestoreChoice{{"a", "replace", ""}}); err != nil {
		t.Fatal(err)
	}
	assertSample(t, path, "new")
	assertSample(t, a.resolveAppPath("data/b/sample"), "original b")
	trash, err := a.browserMgr.ProfileDAO.ListDeleted()
	if err != nil || len(trash) != 1 || trash[0].ProfileId != "a" {
		t.Fatal(trash, err)
	}
	list, err := a.browserMgr.ProfileDAO.List()
	if err != nil || len(list) != 3 {
		t.Fatal(err)
	}
	renamed := false
	for _, profile := range list {
		if profile.ProfileId == "b" {
			continue
		}
		renamed = renamed || profile.ProfileName == "重命名"
		assertSample(t, filepath.Join(a.browserMgr.ResolveUserDataDir(profile), "sample"), "original a")
	}
	if !renamed {
		t.Fatal("copy not renamed")
	}
}
func TestBackupSwitch(t *testing.T) {
	for _, mode := range []string{"full", "light", "cancel", "interrupted", "tamper"} {
		t.Run(mode, func(t *testing.T) {
			a := backupFixture(t)
			root := a.appStateRootAbs()
			kind := "full"
			if mode == "light" {
				kind = "light"
			}
			rec, err := a.LocalBackupCreate(kind, nil)
			if err != nil {
				t.Fatal(err)
			}
			p, err := a.LocalBackupPreview(rec.ID)
			if err != nil || !p.CanRestoreAll {
				t.Fatal(p, err)
			}
			path := a.resolveAppPath("data/a/sample")
			os.WriteFile(path, []byte("new"), 0600)
			if _, err = a.LocalBackupRestore(rec.ID, p.Token, true, nil); err != nil {
				t.Fatal(err)
			}
			assertSample(t, path, "new")
			pending := a.resolveAppPath(".ant-restore")
			if mode == "cancel" {
				if err = a.LocalBackupCancelRestore(); err != nil {
					t.Fatal(err)
				}
				if backupPathExists(pending) {
					t.Fatal("pending still present")
				}
				return
			}
			var j restoreJournal
			raw, err := os.ReadFile(filepath.Join(pending, "pending.json"))
			if err != nil || json.Unmarshal(raw, &j) != nil {
				t.Fatal(err)
			}
			old := a.resolveAppPath("backups/before-restore-" + j.ID)
			if mode == "interrupted" {
				os.WriteFile(filepath.Join(pending, "switching"), []byte(j.ID), 0600)
				if err = moveRestoreFile(a.appDataDir(), filepath.Join(old, "data")); err != nil {
					t.Fatal(err)
				}
				if err = moveRestoreFile(filepath.Join(pending, "ready", "data"), a.appDataDir()); err != nil {
					t.Fatal(err)
				}
			}
			if mode == "tamper" {
				os.WriteFile(filepath.Join(pending, "ready", "config.yaml"), []byte("modified"), 0600)
			}
			msg, err := finishRestoreSwitch(root)
			if err != nil {
				t.Fatal(err)
			}
			if mode == "full" || mode == "light" {
				if !strings.Contains(msg, "成功") {
					t.Fatal(msg)
				}
				if mode == "full" {
					assertSample(t, path, "original a")
					assertSample(t, filepath.Join(old, "data/a/sample"), "new")
				} else {
					assertSample(t, path, "new")
				}
			} else {
				if !strings.Contains(msg, "未应用") {
					t.Fatal(msg)
				}
				assertSample(t, path, "new")
			}
			if msg, err = finishRestoreSwitch(root); err != nil || msg != "" {
				t.Fatal("replay", msg, err)
			}
		})
	}
}
func TestScheduleAndRetention(t *testing.T) {
	a := backupFixture(t)
	plan, _ := a.localPlan()
	plan.Daily = true
	plan.Weekly = true
	plan.EveryDays = 2
	plan.KeepLight = 1
	plan.DailySince = "2026-12-12T17:00:00Z"
	plan.WeeklySince = plan.DailySince
	now := time.Date(2026, 12, 14, 1, 0, 0, 0, time.UTC)
	if light, full := dueLocalBackup(plan, "", "", now); !light || !full {
		t.Fatal("missed first run")
	}
	if light, full := dueLocalBackup(plan, "2026-12-13T08:00:00Z", "2026-12-13T08:00:00Z", now); light || full {
		t.Fatal("duplicate backup")
	}
	if err := a.LocalBackupSavePlan(plan); err != nil {
		t.Fatal(err)
	}
	manual, err := a.LocalBackupCreate("light", nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := a.makeBackup(context.Background(), "light", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	second, err := a.makeBackup(context.Background(), "light", nil, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, rec := range []string{manual.ID, second.ID} {
		if _, err = a.LocalBackupVerify(rec); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = a.LocalBackupVerify(first.ID); err == nil {
		t.Fatal("old auto retained")
	}
}
