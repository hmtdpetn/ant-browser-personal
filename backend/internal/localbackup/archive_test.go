package localbackup

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestArchiveIntegrity(t *testing.T) {
	for _, name := range []string{"../x", "/x", "C:/x", "dir/./x", "x\\xx", "x.", "x /y", "t:z", "./x", "x//z"} {
		if SafeName(name) {
			t.Fatal(name)
		}
	}
	dir := t.TempDir()
	sample := filepath.Join(dir, "original")
	os.WriteFile(sample, []byte("value"), 0600)
	dst := filepath.Join(dir, "test.zip")
	r := Record{ID: "test", Kind: "profiles", CreatedAt: time.Now().Format(time.RFC3339Nano)}
	if _, err := Create(context.Background(), dst, r, []Source{{sample, "profiles.json"}}, nil); err != nil {
		t.Fatal(err)
	}
	z, _, err := Open(dst)
	if err != nil {
		t.Fatal(err)
	}
	var b bytes.Buffer
	zw := zip.NewWriter(&b)
	w, _ := zw.Create("profiles.json")
	w.Write([]byte("other"))
	if err = zw.Copy(z.File[1]); err != nil {
		t.Fatal(err)
	}
	zw.Close()
	z.Close()
	os.WriteFile(dst, b.Bytes(), 0600)
	if _, err = Verify(context.Background(), dst, "", nil); err == nil {
		t.Fatal("modified file accepted")
	}
}
