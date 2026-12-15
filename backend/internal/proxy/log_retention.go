package proxy

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"sort"
	"time"
)

const bridgeLogLimit = 8 << 20
const bridgeLogBudget = 128 << 20

var bridgeLogNames = map[string][]string{
	"_xray":    {"xray-error.log", "xray-stderr.log"},
	"_singbox": {"singbox.log", "singbox-stderr.log"},
	"_mihomo":  {"mihomo-stderr.log"},
}

func plainBridgeDir(path string) bool {
	info, err := os.Lstat(path)
	return err == nil && info.IsDir() && info.Mode()&os.ModeSymlink == 0
}

// PruneBridgeLogs never walks profiles, backups, audit files or user-supplied
// directory names. Only immediate 64-hex bridge directories are eligible.
func PruneBridgeLogs(root string, now time.Time) {
	if root == "" || !filepath.IsAbs(root) || !plainBridgeDir(root) {
		return
	}
	type logEntry struct {
		path     string
		size     int64
		modified time.Time
	}
	var entries []logEntry
	var total int64
	for family, names := range bridgeLogNames {
		folder := filepath.Join(root, family)
		if !plainBridgeDir(folder) {
			continue
		}
		dirs, _ := os.ReadDir(folder)
		for _, d := range dirs {
			if !d.IsDir() || len(d.Name()) != 64 {
				continue
			}
			if _, err := hex.DecodeString(d.Name()); err != nil {
				continue
			}
			dir := filepath.Join(folder, d.Name())
			if !plainBridgeDir(dir) {
				continue
			}
			for _, name := range names {
				for _, suffix := range []string{"", ".1"} {
					p := filepath.Join(dir, name+suffix)
					fi, err := os.Lstat(p)
					if err != nil || !fi.Mode().IsRegular() {
						continue
					}
					total += fi.Size()
					entries = append(entries, logEntry{p, fi.Size(), fi.ModTime()})
				}
			}
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].modified.Before(entries[j].modified) })
	for _, e := range entries {
		age := now.Sub(e.modified)
		// Never evict recently active logs just to meet the soft budget.
		if age < 24*time.Hour || (age < 7*24*time.Hour && total <= bridgeLogBudget) {
			break
		}
		fi, err := os.Lstat(e.path)
		if err == nil && fi.Mode().IsRegular() && fi.ModTime().Equal(e.modified) && fi.Size() == e.size && os.Remove(e.path) == nil {
			total -= e.size
		}
	}
}

// Rotate only on bridge startup so an active process's output is never truncated.
func rotateBridgeLog(path string) {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() < bridgeLogLimit {
		return
	}
	prev := path + ".1"
	if other, err := os.Lstat(prev); err == nil && !other.Mode().IsRegular() {
		return
	}
	_ = os.Rename(path, prev)
}
