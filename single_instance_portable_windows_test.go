//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPortableControllerLock(t *testing.T) {
	dir := t.TempDir()
	state := filepath.Join(dir, "temp", "controller")
	if singleInstanceStateRoot(dir) != state {
		t.Fatal("controller lock not portable")
	}
	g, primary, err := acquireSingleInstance(dir)
	if err != nil || !primary {
		t.Fatal(err)
	}
	defer g.Close()
	info, err := readSingleInstanceLock(filepath.Join(state, singleInstanceLockFile))
	if err != nil || info.PID != os.Getpid() || info.Addr == "" {
		t.Fatal("second launch cannot read activation address", err)
	}
	if lock, again, e := tryLockSingleInstanceFile(g.lockPath); e != nil || again || lock != nil {
		t.Fatal("two controllers admitted", e)
	}
	other, ok, e := acquireSingleInstance(t.TempDir())
	if e != nil || !ok {
		t.Fatal(e)
	}
	other.Close()
}
