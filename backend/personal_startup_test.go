package backend

import (
	"ant-chrome/backend/internal/config"
	"os"
	"testing"
)

func TestStartupPreservesDamagedConfigAndOrphans(t *testing.T) {
	a := NewApp(t.TempDir())
	path := a.resolveAppPath("config.yaml")
	invalid := "database: [broken"
	if err := os.WriteFile(path, []byte(invalid), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadConfig(path); err == nil {
		t.Fatal("silently rebuilt malformed config")
	}
	assertSample(t, path, invalid)
	cfg := config.DefaultConfig()
	if err := os.MkdirAll(a.resolveAppPath("data/a"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(a.resolveAppPath("data/a/Local State"), []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	if db, err := a.startupInitDatabase(cfg); err == nil {
		db.Close()
		t.Fatal("created replacement database beside existing profile")
	}
	if backupPathExists(a.resolveAppPath("data/app.db")) {
		t.Fatal("unexpected database")
	}
}
func TestTrashIsNotAnEmptyInstallation(t *testing.T) {
	a := backupFixture(t)
	for _, id := range []string{"a", "b"} {
		if err := a.browserMgr.Delete(id); err != nil {
			t.Fatal(err)
		}
	}
	if a.emptyProfileStore() {
		t.Fatal("trash would be reimported or assigned a new default")
	}
}
