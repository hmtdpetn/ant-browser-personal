package backend

import (
	"archive/zip"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ant-chrome/backend/internal/browser"
	"ant-chrome/backend/internal/config"
	"ant-chrome/backend/internal/database"
	"ant-chrome/backend/internal/localbackup"
)

// This opt-in release check operates entirely in TempDir. It never starts the
// controller, resolves live profile IDs, or uses any network services.
func TestOfflineFullBackupRoundTrip(t *testing.T) {
	source := os.Getenv("ANT_PERSONAL_OFFLINE_FULL_ZIP")
	if source == "" {
		t.Skip("optional large offline backup round trip")
	}
	root := t.TempDir()
	z, err := zip.OpenReader(source)
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	expected := map[string][32]byte{}
	for _, entry := range z.File {
		name := entry.Name
		if !strings.HasPrefix(name, "data/") || entry.FileInfo().IsDir() {
			continue
		}
		if !localbackup.SafeName(name) || !entry.Mode().IsRegular() {
			t.Fatal("unsafe fixture")
		}
		rel := strings.TrimPrefix(name, "data/")
		switch strings.SplitN(rel, "/", 2)[0] {
		case "_xray", "_singbox", "_mihomo", "_gateway", "logs", "db-backups":
			continue
		}
		if backupShouldSkipAppDBFile(rel) && rel != "app.db" {
			continue
		}
		path := filepath.Join(root, filepath.FromSlash(name))
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal("fixture mkdir failed")
		}
		sum, e := writeFixtureFile(entry, path)
		if e != nil {
			t.Fatal("fixture extraction failed", e)
		}
		if name != "data/app.db" {
			expected[name] = sum
		}
	}
	t.Logf("extracted %d offline data files", len(expected))
	a := NewApp(root, "2.4.0")
	a.config = config.DefaultConfig()
	if err = a.config.Save(a.resolveAppPath("config.yaml")); err != nil {
		t.Fatal(err)
	}
	dbFile := a.resolveAppPath("data/app.db")
	if err = database.VerifyImage(dbFile); err != nil {
		t.Fatal(err)
	}
	a.db, err = database.NewDB(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	defer a.db.Close()
	if err = a.db.MigrateWithBackup(a.resolveAppPath("backups/upgrades")); err != nil {
		t.Fatal(err)
	}
	m := browser.NewManager(a.config, root)
	m.ProfileDAO = browser.NewSQLiteProfileDAO(a.db.GetConn())
	m.ExtensionDAO = browser.NewSQLiteExtensionDAO(a.db.GetConn())
	a.browserMgr = m
	original, err := m.ProfileDAO.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range original {
		if filepath.IsAbs(p.UserDataDir) || !backupPathWithin(m.ResolveUserDataDir(p), a.appDataDir()) {
			t.Fatal("external fixture profile excluded from test")
		}
	}
	t.Logf("testing %d profiles", len(original))
	rec, err := a.LocalBackupCreate("full", nil)
	if err != nil {
		t.Fatal("creation", err)
	}
	t.Logf("verified %d archive files, %d bytes", rec.Files, rec.Size)
	preview, err := a.LocalBackupPreview(rec.ID)
	if err != nil || !preview.CanRestoreAll || len(preview.Rows) != len(original) {
		t.Fatal("bad preview", err)
	}
	withDirs := 0
	for _, r := range preview.Rows {
		if r.HasData {
			withDirs++
		}
	}
	t.Logf("%d profiles with existing directories", withDirs)
	if _, err = a.LocalBackupRestore(rec.ID, preview.Token, true, nil); err != nil {
		t.Fatal("restore", err)
	}
	if err = a.db.Close(); err != nil {
		t.Fatal(err)
	}
	msg, err := finishRestoreSwitch(root)
	if err != nil || !strings.Contains(msg, "恢复成功") {
		t.Fatal("restore switch failed", err)
	}
	restored, err := database.NewDB(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	rows, err := browser.NewSQLiteProfileDAO(restored.GetConn()).List()
	if err != nil || len(rows) != len(original) {
		t.Fatal("profile count changed")
	}
	byID := map[string]*browser.Profile{}
	for _, p := range original {
		byID[p.ProfileId] = p
	}
	for _, p := range rows {
		old := byID[p.ProfileId]
		if old == nil || p.ProfileName != old.ProfileName || p.UserDataDir != old.UserDataDir || p.ProxyId != old.ProxyId || p.ProxyConfig != old.ProxyConfig {
			t.Fatal("profile binding changed")
		}
	}
	for name, want := range expected {
		f, e := os.Open(filepath.Join(root, filepath.FromSlash(name)))
		if e != nil {
			t.Fatal("missing file after restore")
		}
		hash := sha256.New()
		_, e = io.Copy(hash, f)
		f.Close()
		if e != nil || [32]byte(hash.Sum(nil)) != want {
			t.Fatal("restored file does not match source")
		}
	}
	t.Logf("verified %d restored file hashes and %d identities/paths/fixed proxy bindings", len(expected), len(rows))
}
func writeFixtureFile(entry *zip.File, path string) ([32]byte, error) {
	in, err := entry.Open()
	if err != nil {
		return [32]byte{}, err
	}
	defer in.Close()
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return [32]byte{}, err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, h), in)
	if e := out.Close(); err == nil {
		err = e
	}
	return [32]byte(h.Sum(nil)), err
}
