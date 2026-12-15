package database

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGuardedUpgradeAndRepair(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "app.db")
	backup := filepath.Join(root, "upgrades")
	d, err := NewDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err = d.conn.Exec(versionTable); err != nil {
		t.Fatal(err)
	}
	for _, m := range migrations {
		if m.version <= 17 {
			if err = d.applyMigration(m); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err = d.conn.Exec(`INSERT INTO browser_profiles(profile_id,profile_name,created_at,updated_at) VALUES('keep-me','saved',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP);
 ALTER TABLE browser_proxies DROP COLUMN preferred_kernel;`); err != nil {
		t.Fatal(err)
	}
	if err = d.MigrateWithBackup(backup); err != nil {
		t.Fatal(err)
	}
	if err = d.MigrateWithBackup(backup); err != nil {
		t.Fatal(err)
	}
	items, err := os.ReadDir(backup)
	if err != nil || len(items) != 1 {
		t.Fatalf("backup count %v %v", items, err)
	}
	if err = VerifyImage(filepath.Join(backup, items[0].Name())); err != nil {
		t.Fatal(err)
	}
	if _, err = d.conn.Exec("SELECT preferred_kernel FROM browser_proxies"); err != nil {
		t.Fatal(err)
	}
	var name string
	if err = d.conn.QueryRow("SELECT profile_name FROM browser_profiles WHERE profile_id='keep-me'").Scan(&name); err != nil || name != "saved" {
		t.Fatal("profile lost")
	}
	if _, err = d.conn.Exec("INSERT INTO schema_migrations(version) VALUES(999)"); err != nil {
		t.Fatal(err)
	}
	if err = d.MigrateWithBackup(backup); err == nil {
		t.Fatal("accepted a future schema")
	}
}
func TestNeverContinueWithoutSnapshot(t *testing.T) {
	root := t.TempDir()
	db, err := NewDB(filepath.Join(root, "app.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.conn.Exec(versionTable); err != nil {
		t.Fatal(err)
	}
	if err = db.applyMigration(migrations[0]); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(root, "not-a-folder")
	if err = os.WriteFile(bad, []byte("do not overwrite"), 0600); err != nil {
		t.Fatal(err)
	}
	if err = db.MigrateWithBackup(bad); err == nil {
		t.Fatal("upgrade should stop")
	}
	var n int
	if err = db.conn.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&n); err != nil || n != 1 {
		t.Fatal("partially upgraded")
	}
}
