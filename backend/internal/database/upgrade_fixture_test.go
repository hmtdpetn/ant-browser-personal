package database

import (
	"archive/zip"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Optional release acceptance test. Only the database from an offline backup is
// used. Never open the installed database or print any rows or credentials.
func TestOfflinePersonalUpgrade(t *testing.T) {
	archive := os.Getenv("ANT_OFFLINE_UPGRADE_ZIP")
	if archive == "" {
		t.Skip("provide an offline ZIP snapshot to verify a real installation")
	}
	dir := t.TempDir()
	z, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	f, err := z.Open("data/app.db")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if wal, err := z.Open("data/app.db-wal"); err == nil {
		st, e := wal.Stat()
		wal.Close()
		if e != nil || st.Size() != 0 {
			t.Fatal("source has pending WAL, use a checkpointed copy")
		}
	}
	path := filepath.Join(dir, "app.db")
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(out, f)
	out.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err = VerifyImage(path); err != nil {
		t.Fatal(err)
	}
	db, err := NewDB(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var old int
	if err = db.conn.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&old); err != nil || old != 17 {
		t.Fatal("requires a personal schema v17 source")
	}
	rows, err := db.conn.Query("SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name<>'schema_migrations' ORDER BY name")
	if err != nil {
		t.Fatal(err)
	}
	var tables []string
	for rows.Next() {
		var name string
		if err = rows.Scan(&name); err != nil {
			t.Fatal(err)
		}
		tables = append(tables, name)
	}
	if err = rows.Close(); err != nil {
		t.Fatal(err)
	}
	before := map[string]string{}
	for _, table := range tables {
		before[table], _ = fixtureTable(t, db.conn, table)
	}
	copies := filepath.Join(dir, "backups")
	for i := 0; i < 2; i++ {
		if err = db.MigrateWithBackup(copies); err != nil {
			t.Fatal(err)
		}
	}
	backups, err := os.ReadDir(copies)
	if err != nil || len(backups) != 1 {
		t.Fatal("missing or repeated automatic snapshot")
	}
	backup, err := NewDB(filepath.Join(copies, backups[0].Name()))
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	var current, pre int
	if err = db.conn.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&current); err != nil || current != migrations[len(migrations)-1].version {
		t.Fatal("incomplete migration")
	}
	if err = backup.conn.QueryRow("SELECT max(version) FROM schema_migrations").Scan(&pre); err != nil || pre != old {
		t.Fatal("wrong backup version")
	}
	for _, table := range tables {
		after, n := fixtureTable(t, db.conn, table)
		saved, _ := fixtureTable(t, backup.conn, table)
		if after != before[table] || saved != before[table] {
			t.Fatalf("table changed: %q", table)
		}
		t.Logf("matched %s rows=%d", table, n)
	}
	t.Logf("migrated %d to %d with %d unchanged tables; verified rollback image", old, current, len(tables))
}
func fixtureTable(t *testing.T, db *sql.DB, name string) (string, int) {
	t.Helper()
	rows, err := db.Query(`SELECT * FROM "` + strings.ReplaceAll(name, `"`, `""`) + `" ORDER BY rowid`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	cols, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	data := make([]any, len(cols))
	args := make([]any, len(cols))
	for i := range args {
		args[i] = &data[i]
	}
	h := sha256.New()
	writer := json.NewEncoder(h)
	count := 0
	if err = writer.Encode(cols); err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		if err = rows.Scan(args...); err != nil {
			t.Fatal(err)
		}
		if err = writer.Encode(data); err != nil {
			t.Fatal(err)
		}
		count++
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), count
}
func TestPersonalVersionSeries(t *testing.T) {
	for v := 13; v <= 17; v++ {
		t.Run(fmt.Sprintf("from%d", v), func(t *testing.T) {
			root := t.TempDir()
			d, e := NewDB(filepath.Join(root, "app.db"))
			if e != nil {
				t.Fatal(e)
			}
			defer d.Close()
			if _, e = d.conn.Exec(versionTable); e != nil {
				t.Fatal(e)
			}
			for _, m := range migrations {
				if m.version <= v {
					if e = d.applyMigration(m); e != nil {
						t.Fatal(e)
					}
				}
			}
			if _, e = d.conn.Exec("INSERT INTO browser_profiles(profile_id,profile_name,user_data_dir,proxy_id,created_at,updated_at) VALUES('old','keep','old','bound',CURRENT_TIMESTAMP,CURRENT_TIMESTAMP)"); e != nil {
				t.Fatal(e)
			}
			if e = d.MigrateWithBackup(filepath.Join(root, "upgrades")); e != nil {
				t.Fatal(e)
			}
			var bound string
			if e = d.conn.QueryRow("SELECT proxy_id FROM browser_profiles WHERE profile_id='old'").Scan(&bound); e != nil || bound != "bound" {
				t.Fatal("binding changed")
			}
		})
	}
}
