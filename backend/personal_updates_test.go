package backend

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStablePersonalRelease(t *testing.T) {
	for _, value := range []struct {
		known, next string
		newer       bool
	}{{"2.3.0", "v2.4.0", true}, {"2.10.1", "2.4.7", false}, {"2.4.0", "2.4.0", false}} {
		ok, err := personalNewer(value.next, value.known)
		if err != nil || ok != value.newer {
			t.Fatal(err)
		}
	}
	for _, bad := range []string{"2", "v2.4.0-beta", "v2.4.0/../../x", "v-1.0.0", "2.3.00"} {
		if _, err := personalVersion(bad); err == nil {
			t.Fatal(bad)
		}
	}
	for _, name := range []string{"https://github.com.other.test/x", "https://user@github.com/x", "http://github.com", "file:///download", "https://github.com:8800/x"} {
		u, _ := url.Parse(name)
		if updateAllowed(u) {
			t.Fatal(name)
		}
	}
	raw := fmt.Sprintf(`{"tag_name":"v2.5.0","assets":[{"name":"AntBrowser-2.5.0-windows-amd64-portable.zip","size":10,"digest":"sha256:%s"}]}`, strings.Repeat("a", 64))
	var r personalRelease
	if err := json.Unmarshal([]byte(raw), &r); err != nil {
		t.Fatal(err)
	}
	if result, err := releaseAsset(r); err != nil || result.size != 10 || result.version != "2.5.0" {
		t.Fatal(result, err)
	}
	r.Assets[0].Digest = ""
	if _, err := releaseAsset(r); err == nil {
		t.Fatal("accepted missing digest")
	}
}
func TestUpdateArchiveOnlyController(t *testing.T) {
	folder := t.TempDir()
	buf := &bytes.Buffer{}
	z := zip.NewWriter(buf)
	for _, name := range []string{"ant-chrome.exe", "config.yaml", "data/app.db", "../forbidden"} {
		file, err := z.Create("AntBrowser-2.5.0-windows-amd64-portable/" + name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Write([]byte("content-" + name))
	}
	z.Close()
	digest := sha256.Sum256(buf.Bytes())
	asset := updateAsset{version: "2.5.0", name: "AntBrowser-2.5.0-windows-amd64-portable.zip", size: int64(buf.Len()), digest: "bad"}
	if _, err := unpackController(asset, folder, bytes.NewReader(buf.Bytes()), io.Discard); err == nil {
		t.Fatal("bad digest accepted")
	}
	asset.digest = hex.EncodeToString(digest[:])
	hash, err := unpackController(asset, folder, buf, io.Discard)
	if err != nil || !sameProgram(filepath.Join(folder, "next.exe"), hash) {
		t.Fatal(err)
	}
	files, _ := os.ReadDir(folder)
	if len(files) != 1 || files[0].Name() != "next.exe" {
		t.Fatal(files)
	}
	a := backupFixture(t)
	if err = a.db.Snapshot(filepath.Join(folder, "app.db")); err != nil {
		t.Fatal(err)
	}
	before, _ := backupSHA256File(filepath.Join(folder, "app.db"))
	if err = preflightDatabase(folder, "2.5.0"); err != nil {
		t.Fatal(err)
	}
	after, _ := backupSHA256File(filepath.Join(folder, "app.db"))
	if before != after {
		t.Fatal("preflight altered backup")
	}
	if _, _, err = updatePaths(filepath.Join(folder, "next.exe"), "next.exe"); err == nil {
		t.Fatal("unbound helper path")
	}
}
func TestPersonalReleaseNetwork(t *testing.T) {
	if os.Getenv("ANT_PERSONAL_QA_PUBLIC_RELEASE") != "1" {
		t.Skip("network smoke test requires explicit opt in")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if os.Getenv("ANT_PERSONAL_QA_PROXY") == "1" {
		ctx = context.WithValue(ctx, updateProxyContextKey{}, 7890)
	}
	asset, err := fetchPersonalRelease(ctx)
	if err != nil || asset.digest == "" {
		t.Fatal(err)
	}
	t.Log("stable release", asset.name, asset.size)
	if os.Getenv("ANT_PERSONAL_QA_DOWNLOAD") == "1" {
		folder := t.TempDir()
		h, err := downloadController(ctx, asset, folder, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		t.Log("controller sha256", h)
	}
}
func TestPersonalInbox(t *testing.T) {
	a, _ := testProxyServer(t)
	a.notify("backup", "success", "one", "done", backupDest)
	a.notify("update", "info", "two", "next", updateDest)
	items, err := a.InboxList()
	if err != nil || len(items) != 2 || items[0].Title != "two" {
		t.Fatal(items, err)
	}
	if err = a.InboxMarkRead(items[0].ID); err != nil {
		t.Fatal(err)
	}
	items, _ = a.InboxList()
	if !items[0].Seen || items[1].Seen {
		t.Fatal(items)
	}
	if err = a.InboxMarkRead(0); err != nil {
		t.Fatal(err)
	}
	if err = a.InboxClear(); err != nil {
		t.Fatal(err)
	}
	if items, _ = a.InboxList(); len(items) != 0 {
		t.Fatal(items)
	}
}
