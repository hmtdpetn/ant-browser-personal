package proxy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestRetentionNeverTouchesUserData(t *testing.T) {
	now := time.Now()
	root := t.TempDir()
	key := strings.Repeat("a", 64)
	for _, p := range []string{"_xray/" + key + "/xray-error.log", "_xray/" + key + "/xray-error.log.1", "_xray/" + key + "/xray-config.json", "_xray/Default/xray-error.log", "_xray/" + key + "/History", "_xray/" + key + "/xray-stderr.log", "logs/profile-delete-audit.jsonl", "default/Default/History", "app.db"} {
		path := filepath.Join(root, p)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("unchanged"), 0600); err != nil {
			t.Fatal(err)
		}
		if !strings.HasSuffix(p, "stderr.log") {
			old := now.Add(-10 * 24 * time.Hour)
			if err := os.Chtimes(path, old, old); err != nil {
				t.Fatal(err)
			}
		}
		PruneBridgeLogs(root, now)
		data, err := os.ReadFile(path)
		if strings.HasPrefix(p, "_xray/"+key+"/xray-error.log") {
			if !os.IsNotExist(err) {
				t.Errorf("not removed %s", p)
			}
		} else if err != nil || string(data) != "unchanged" {
			t.Errorf("protected file changed %s", p)
		}
	}
}
func TestBridgeRotation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "xray-error.log")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, bridgeLogLimit); err != nil {
		t.Fatal(err)
	}
	rotateBridgeLog(path)
	if f, err := os.Stat(path + ".1"); err != nil || f.Size() != bridgeLogLimit {
		t.Fatal("rotation failed", err)
	}
}
