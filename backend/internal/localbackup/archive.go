// Package localbackup implements local-only, versioned ZIP archives. Archives
// are built alongside their final path and re-read before being published.
package localbackup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	Format   = "ant-personal-local-v1"
	MaxFiles = 750000
	maxBytes = int64(256) << 30
	maxIndex = int64(192) << 20
)

type Record struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	CreatedAt  string `json:"createdAt"`
	Automatic  bool   `json:"automatic"`
	AppVersion string `json:"appVersion"`
	Count      int    `json:"count"`
	Files      int    `json:"files"`
	Size       int64  `json:"size"`
	Name       string `json:"name"`
}
type Item struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}
type Manifest struct {
	Format string `json:"format"`
	Record Record `json:"record"`
	Files  []Item `json:"files"`
}
type Source struct{ Path, Name string }
type Progress func(phase string, files, total int)

func (p Progress) send(phase string, n, total int) {
	if p != nil && (n == total || n == 0 || n%150 == 0) {
		p(phase, n, total)
	}
}

func SafeName(s string) bool {
	if !fs.ValidPath(s) || s == "." || strings.ContainsAny(s, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(s)) {
		return false
	}
	for _, part := range strings.Split(s, "/") {
		if strings.TrimRight(part, ". ") != part {
			return false
		}
	}
	return true
}

// A caller can exclude connector work directories and the live SQLite files.
// Never follow symbolic links out of a profile.
func Tree(ctx context.Context, root, prefix string, skip func(string) bool) ([]Source, error) {
	var sources []Source
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if skip != nil && skip(rel) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("备份范围存在链接，已停止以免越界: %s", rel)
		}
		if d.IsDir() {
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("不支持的文件类型: %s", rel)
		}
		sources = append(sources, Source{path, prefix + "/" + rel})
		return nil
	})
	return sources, err
}

func Create(ctx context.Context, path string, record Record, sources []Source, progress Progress) (Record, error) {
	if len(sources) == 0 || len(sources) > MaxFiles {
		return record, errors.New("备份文件数超出范围")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return record, err
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return record, errors.New("目标备份已存在")
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".ant-*.partial")
	if err != nil {
		return record, err
	}
	tmp := out.Name()
	defer os.Remove(tmp)
	defer out.Close()
	record.Files = len(sources)
	m := Manifest{Format: Format, Record: record, Files: make([]Item, 0, len(sources))}
	z := zip.NewWriter(out)
	total := int64(0)
	seen := map[string]bool{}
	progress.send("writing", 0, len(sources))
	for i, f := range sources {
		if ctx.Err() != nil {
			return record, ctx.Err()
		}
		key := strings.ToLower(f.Name)
		if !SafeName(f.Name) || key == "manifest.json" || seen[key] {
			return record, fmt.Errorf("备份路径无效或重复: %s", f.Name)
		}
		seen[key] = true
		info, err := os.Lstat(f.Path)
		if err != nil {
			return record, err
		}
		if !info.Mode().IsRegular() || info.Size() > maxBytes-total {
			return record, errors.New("备份超出容量或文件类型不支持")
		}
		item, err := writeEntry(z, f, info)
		if err != nil {
			return record, err
		}
		m.Files = append(m.Files, item)
		total += item.Size
		progress.send("writing", i+1, len(sources))
	}
	h, err := z.Create("manifest.json")
	if err != nil {
		return record, err
	}
	if err = json.NewEncoder(h).Encode(m); err != nil {
		return record, err
	}
	if err = z.Close(); err != nil {
		return record, err
	}
	if err = out.Sync(); err != nil {
		return record, err
	}
	if err = out.Close(); err != nil {
		return record, err
	}
	checked, err := Verify(ctx, tmp, "", progress)
	if err != nil {
		return record, fmt.Errorf("备份未通过校验: %w", err)
	}
	if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return record, errors.New("备份文件名冲突")
	}
	if err = os.Rename(tmp, path); err != nil {
		return record, err
	}
	return checked.Record, nil
}

func writeEntry(z *zip.Writer, f Source, before fs.FileInfo) (Item, error) {
	entry := Item{Path: f.Name}
	in, err := os.Open(f.Path)
	if err != nil {
		return entry, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil || !os.SameFile(before, info) {
		return entry, errors.New("源文件已被替换")
	}
	hdr, err := zip.FileInfoHeader(info)
	if err != nil {
		return entry, err
	}
	hdr.Name = f.Name
	hdr.Method = zip.Deflate
	w, err := z.CreateHeader(hdr)
	if err != nil {
		return entry, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(w, h), in)
	if err != nil {
		return entry, err
	}
	after, err := in.Stat()
	if err != nil || n != before.Size() || after.Size() != n || !before.ModTime().Equal(after.ModTime()) {
		return entry, fmt.Errorf("备份时文件已变化: %s", f.Name)
	}
	entry.Size = n
	entry.SHA256 = hex.EncodeToString(h.Sum(nil))
	return entry, nil
}

func Open(path string) (*zip.ReadCloser, Manifest, error) {
	var m Manifest
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, m, err
	}
	fail := func(msg string) (*zip.ReadCloser, Manifest, error) { z.Close(); return nil, m, errors.New(msg) }
	n := len(z.File) - 1
	if n < 1 || n > MaxFiles || z.File[n].Name != "manifest.json" || z.File[n].UncompressedSize64 > uint64(maxIndex) {
		return fail("不支持的备份格式或文件数超限")
	}
	f, err := z.File[n].Open()
	if err != nil {
		return fail("无法读取备份清单")
	}
	raw, err := io.ReadAll(io.LimitReader(f, maxIndex+1))
	f.Close()
	if err != nil || json.Unmarshal(raw, &m) != nil || m.Format != Format || n != len(m.Files) || n != m.Record.Files {
		return fail("备份清单不完整")
	}
	if m.Record.Kind != "light" && m.Record.Kind != "full" && m.Record.Kind != "profiles" {
		return fail("未知备份类型")
	}
	if _, err = time.Parse(time.RFC3339Nano, m.Record.CreatedAt); err != nil {
		return fail("时间戳无效")
	}
	var total int64
	paths := map[string]bool{"manifest.json": true}
	for i, item := range m.Files {
		e := z.File[i]
		key := strings.ToLower(item.Path)
		if !SafeName(item.Path) || paths[key] || e.Name != item.Path || !e.Mode().IsRegular() || item.Size < 0 || e.UncompressedSize64 != uint64(item.Size) || item.Size > maxBytes-total || len(item.SHA256) != 64 {
			return fail("文件清单或路径异常")
		}
		paths[key] = true
		total += item.Size
	}
	if !paths["profiles.json"] || m.Record.Kind != "profiles" && (!paths["data/app.db"] || !paths["config.yaml"]) {
		return fail("备份缺少必要文件")
	}
	if stat, err := os.Stat(path); err == nil {
		m.Record.Size = stat.Size()
	}
	return z, m, nil
}

// Extract only into a newly-created empty staging directory, never the user's data.
func Verify(ctx context.Context, path, dest string, progress Progress) (Manifest, error) {
	return VerifySelected(ctx, path, dest, progress, nil)
}

// Verify the entire archive even for a selected import. Materialize only the
// chosen directories, never other profiles or the source controller database.
func VerifySelected(ctx context.Context, path, dest string, progress Progress, pick func(string) bool) (Manifest, error) {
	z, m, err := Open(path)
	if err != nil {
		return m, err
	}
	defer z.Close()
	if dest != "" {
		if err = os.Mkdir(dest, 0700); err != nil {
			return m, err
		}
	}
	progress.send("checking", 0, len(m.Files))
	for i, item := range m.Files {
		if ctx.Err() != nil {
			return m, ctx.Err()
		}
		target := dest
		if pick != nil && !pick(item.Path) {
			target = ""
		}
		if err := verifyFile(z.File[i], item, target); err != nil {
			return m, fmt.Errorf("文件校验失败 (%s): %w", item.Path, err)
		}
		progress.send("checking", i+1, len(m.Files))
	}
	return m, nil
}

func verifyFile(f *zip.File, item Item, dest string) error {
	in, err := f.Open()
	if err != nil {
		return err
	}
	defer in.Close()
	hash := sha256.New()
	var out io.Writer = hash
	var file *os.File
	if dest != "" {
		path := filepath.Join(dest, filepath.FromSlash(item.Path))
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		file, err = os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		out = io.MultiWriter(hash, file)
	}
	n, err := io.Copy(out, io.LimitReader(in, item.Size+1))
	if file != nil {
		if e := file.Close(); err == nil {
			err = e
		}
	}
	if err != nil {
		return err
	}
	if n != item.Size || item.SHA256 != hex.EncodeToString(hash.Sum(nil)) {
		return errors.New("文件长度或 SHA-256 不匹配")
	}
	return nil
}
