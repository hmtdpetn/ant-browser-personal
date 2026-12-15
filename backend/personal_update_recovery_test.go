package backend

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"ant-chrome/backend/internal/database"
	"github.com/google/uuid"
)

func TestInstallerCommitAndRollback(t *testing.T) {
	for _, scenario := range []string{"ready", "crash", "timed-out", "changed"} {
		t.Run(scenario, func(t *testing.T) {
			a := backupFixture(t)
			root := a.appStateRootAbs()
			live := filepath.Join(root, "ant-chrome.exe")
			cfg := filepath.Join(root, "config.yaml")
			dbpath := filepath.Join(root, "data", "app.db")
			if err := a.db.Snapshot(dbpath); err != nil {
				t.Fatal(err)
			}
			before, err := os.ReadFile(cfg)
			if err != nil {
				t.Fatal(err)
			}
			folder := filepath.Join(root, "backups", "updates", uuid.NewString())
			if err = os.MkdirAll(folder, 0700); err != nil {
				t.Fatal(err)
			}
			prev, next := filepath.Join(folder, "previous.exe"), filepath.Join(folder, "next.exe")
			for k, v := range map[string]string{prev: "original", live: "original", next: "candidate", filepath.Join(folder, "tested"): "2.5.0"} {
				if err = os.WriteFile(k, []byte(v), 0600); err != nil {
					t.Fatal(err)
				}
			}
			oldHash, _ := backupSHA256File(live)
			nextHash, _ := backupSHA256File(next)
			if scenario == "changed" {
				os.WriteFile(next, []byte("changed"), 0600)
			}
			started, restarted := false, false
			launch := func(r, f, version string) error {
				if r != root || f != folder || version != "2.5.0" {
					t.Fatal("incorrect launch target")
				}
				started = true
				assertSample(t, live, "candidate")
				if scenario == "timed-out" {
					return errUpdateStillRunning
				}
				if scenario != "crash" {
					return nil
				}
				// Simulate a newer schema that stopped partway through startup.
				broken, e := database.NewDB(dbpath)
				if e != nil {
					t.Fatal(e)
				}
				_, e = broken.GetConn().Exec("INSERT INTO schema_migrations(version) VALUES(777);UPDATE browser_profiles SET profile_name='changed'")
				if e != nil {
					t.Fatal(e)
				}
				if e = broken.Close(); e != nil {
					t.Fatal(e)
				}
				if e = os.WriteFile(cfg, []byte("invalid: ["), 0600); e != nil {
					t.Fatal(e)
				}
				return errors.New("fixture stopped before ready")
			}
			restart := func(r string) error { restarted = true; assertSample(t, live, "original"); return nil }
			e := replaceController(root, folder, "2.5.0", nextHash, oldHash, launch, restart)
			if (e == nil) != (scenario == "ready") || started != (scenario != "changed") || restarted != (scenario == "crash") {
				t.Fatal(e, started, restarted)
			}
			want := "candidate"
			if scenario == "crash" || scenario == "changed" {
				want = "original"
			}
			assertSample(t, live, want)
			assertSample(t, cfg, string(before))
			assertSample(t, a.resolveAppPath("data/a/sample"), "original a")
			db, e := database.NewDB(dbpath)
			if e != nil {
				t.Fatal(e)
			}
			defer db.Close()
			if e = db.Migrate(); e != nil {
				t.Fatal(e)
			}
			var count int
			if e = db.GetConn().QueryRow("SELECT count(*) FROM browser_profiles WHERE profile_name!='changed'").Scan(&count); e != nil || count != 2 {
				t.Fatal("record loss", count, e)
			}
		})
	}
}

func TestCancelUpdate(t *testing.T) {
	a := &App{}
	if a.PersonalUpdateCancel() {
		t.Fatal("cancelled absent download")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.personal.updateCancel = cancel
	if !a.PersonalUpdateCancel() || ctx.Err() == nil {
		t.Fatal("download did not cancel")
	}
}
