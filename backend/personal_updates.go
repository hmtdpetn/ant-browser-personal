package backend

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	personalRepo     = "hmtdpetn/ant-browser-personal"
	personalReleases = "https://github.com/" + personalRepo + "/releases"
	personalLatest   = "https://api.github.com/repos/" + personalRepo + "/releases/latest"
	updateDest       = "/maintenance/system"
	maxUpdateSize    = 256 << 20
)

type updateProxyContextKey struct{}

func (a *App) updateContext(ctx context.Context) context.Context {
	var port int
	if a.readOption("updates.port", &port) == nil && port > 0 && port <= 65535 {
		return context.WithValue(ctx, updateProxyContextKey{}, port)
	}
	return ctx
}
func (a *App) PersonalUpdatePort(port int) error {
	if port < 0 || port > 65535 {
		return errors.New("本机代理端口应为 1 到 65535，留空使用默认网络")
	}
	return a.writeOption("updates.port", port)
}

type UpdateStatus struct {
	Port         int    `json:"port"`
	Current      string `json:"current"`
	Latest       string `json:"latest"`
	Available    bool   `json:"available"`
	Supported    bool   `json:"supported"`
	CheckOnStart bool   `json:"checkOnStart"`
	Checked      string `json:"checked"`
	Page         string `json:"page"`
	Size         int64  `json:"size"`
}
type personalRelease struct {
	Tag        string `json:"tag_name"`
	Draft      bool   `json:"draft"`
	Prerelease bool   `json:"prerelease"`
	Assets     []struct {
		Name   string `json:"name"`
		Size   int64  `json:"size"`
		Digest string `json:"digest"`
	} `json:"assets"`
}
type updateAsset struct {
	version, name, digest string
	size                  int64
}

func personalVersion(s string) ([]int, error) {
	parts := strings.Split(strings.TrimPrefix(s, "v"), ".")
	bad := errors.New("无法识别个人版版本号")
	if len(parts) != 3 {
		return nil, bad
	}
	var out []int
	for _, part := range parts {
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 || n > 999999 || strconv.Itoa(n) != part {
			return nil, bad
		}
		out = append(out, n)
	}
	return out, nil
}
func personalNewer(latest, installed string) (bool, error) {
	l, e := personalVersion(latest)
	if e != nil {
		return false, e
	}
	c, e := personalVersion(installed)
	if e != nil {
		return false, e
	}
	for i := range l {
		if l[i] != c[i] {
			return l[i] > c[i], nil
		}
	}
	return false, nil
}

func updateAllowed(u *url.URL) bool {
	if u == nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "api.github.com", "github.com", "release-assets.githubusercontent.com", "objects.githubusercontent.com":
		return true
	}
	return false
}

func personalGET(ctx context.Context, address string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil || !updateAllowed(req.URL) {
		return nil, errors.New("拒绝未知的更新地址")
	}
	req.Header.Set("User-Agent", "AntBrowserPersonal-Update")
	client := http.Client{Timeout: 15 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || !updateAllowed(r.URL) {
			return errors.New("更新重定向异常")
		}
		return nil
	}}
	if port, ok := ctx.Value(updateProxyContextKey{}).(int); ok && port > 0 && port <= 65535 {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = http.ProxyURL(&url.URL{Scheme: "http", Host: fmt.Sprintf("127.0.0.1:%d", port)})
		client.Transport = tr
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, errors.New("无法访问 GitHub，请检查网络后重试")
	}
	if resp.StatusCode != 200 {
		resp.Body.Close()
		return nil, fmt.Errorf("GitHub 暂时无法提供更新 (HTTP %d)", resp.StatusCode)
	}
	return resp, nil
}

func releaseAsset(r personalRelease) (updateAsset, error) {
	var out updateAsset
	if _, err := personalVersion(r.Tag); err != nil || !strings.HasPrefix(r.Tag, "v") || r.Draft || r.Prerelease {
		return out, errors.New("仅支持个人版稳定发布")
	}
	out.version = strings.TrimPrefix(r.Tag, "v")
	out.name = "AntBrowser-" + out.version + "-windows-amd64-portable.zip"
	for _, asset := range r.Assets {
		if asset.Name != out.name {
			continue
		}
		hash, err := hex.DecodeString(strings.TrimPrefix(asset.Digest, "sha256:"))
		if out.digest != "" || !strings.HasPrefix(asset.Digest, "sha256:") || err != nil || len(hash) != 32 || asset.Size <= 0 || asset.Size > maxUpdateSize {
			return out, errors.New("发布包缺少唯一可信的 SHA-256 或大小异常")
		}
		out.digest = hex.EncodeToString(hash)
		out.size = asset.Size
	}
	return out, nil
}
func fetchPersonalRelease(ctx context.Context) (updateAsset, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	r, err := personalGET(ctx, personalLatest)
	if err != nil {
		return updateAsset{}, err
	}
	defer r.Body.Close()
	var release personalRelease
	if json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&release) != nil {
		return updateAsset{}, errors.New("GitHub 发布信息不完整")
	}
	return releaseAsset(release)
}
func (a *App) personalUpdateAllowed() bool {
	path, err := os.Executable()
	return err == nil && goruntime.GOOS == "windows" && goruntime.GOARCH == "amd64" && backupSamePath(path, a.resolveAppPath("ant-chrome.exe")) && a.portableRestoreReady()
}
func (a *App) PersonalUpdateStatus() (UpdateStatus, error) {
	var u UpdateStatus
	if err := a.readOption("updates.last", &u); err != nil {
		return u, err
	}
	u.Current = a.appVersion()
	u.Port = 0
	if err := a.readOption("updates.port", &u.Port); err != nil {
		return u, err
	}
	u.Page = personalReleases
	u.Supported = a.personalUpdateAllowed() && u.Size > 0
	u.Available = false
	if _, e := personalVersion(u.Latest); e == nil {
		u.Available, _ = personalNewer(u.Latest, u.Current)
		u.Page += "/tag/v" + strings.TrimPrefix(u.Latest, "v")
	} else {
		u.Latest = ""
	}
	u.CheckOnStart = false
	err := a.readOption("updates.enabled", &u.CheckOnStart)
	return u, err
}
func (a *App) PersonalUpdateOnStart(enable bool) error {
	return a.writeOption("updates.enabled", enable)
}
func (a *App) PersonalUpdateCheck() (UpdateStatus, error) {
	return a.checkPersonalRelease(context.Background())
}
func (a *App) checkPersonalRelease(ctx context.Context) (UpdateStatus, error) {
	u, err := a.PersonalUpdateStatus()
	if err != nil {
		return u, err
	}
	asset, err := fetchPersonalRelease(a.updateContext(ctx))
	if err != nil {
		return u, err
	}
	previous := u.Latest
	u.Latest = asset.version
	u.Size = asset.size
	u.Checked = time.Now().Format(time.RFC3339)
	u.Page = personalReleases + "/tag/v" + asset.version
	u.Available, err = personalNewer(asset.version, u.Current)
	if err != nil {
		return u, err
	}
	u.Supported = asset.digest != "" && a.personalUpdateAllowed()
	if err = a.writeOption("updates.last", u); err != nil {
		return u, err
	}
	if u.Available && previous != u.Latest {
		a.notify("update", "info", "发现个人版 "+u.Latest, "请前往系统维护查看更新。下载和安装均需要手动确认。", updateDest)
	}
	return u, nil
}
func (a *App) checkOnStart(ctx context.Context) {
	var enabled bool
	if a.readOption("updates.enabled", &enabled) != nil || !enabled {
		return
	}
	_, _ = a.checkPersonalRelease(ctx)
}

type updateProgress struct {
	done, total int64
	last        time.Time
	ctx         context.Context
}

func (p *updateProgress) Write(b []byte) (int, error) {
	p.done += int64(len(b))
	if p.ctx != nil && (time.Since(p.last) > 300*time.Millisecond || p.done >= p.total) {
		runtime.EventsEmit(p.ctx, "personal:update", map[string]int64{"done": p.done, "total": p.total})
		p.last = time.Now()
	}
	return len(b), nil
}

func downloadController(ctx context.Context, asset updateAsset, folder string, progress io.Writer) (string, error) {
	if asset.digest == "" || asset.size <= 0 {
		return "", errors.New("缺少可校验的 Windows 发布包")
	}
	r, err := personalGET(ctx, personalReleases+"/download/v"+asset.version+"/"+asset.name)
	if err != nil {
		return "", err
	}
	defer r.Body.Close()
	return unpackController(asset, folder, r.Body, progress)
}
func unpackController(asset updateAsset, folder string, body io.Reader, progress io.Writer) (string, error) {
	zpath := filepath.Join(folder, "download.zip")
	f, err := os.OpenFile(zpath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", err
	}
	defer os.Remove(zpath)
	hash := sha256.New()
	n, e := io.Copy(io.MultiWriter(f, hash, progress), io.LimitReader(body, asset.size+1))
	if err = f.Close(); err != nil {
		return "", err
	}
	if e != nil || n != asset.size {
		return "", fmt.Errorf("下载中断，已收到 %.1f / %.1f MiB，请检查网络或设置本机 HTTP 代理后重试", float64(n)/(1<<20), float64(asset.size)/(1<<20))
	}
	if hex.EncodeToString(hash.Sum(nil)) != asset.digest {
		return "", errors.New("发布包 SHA-256 不匹配，已取消安装")
	}
	z, err := zip.OpenReader(zpath)
	if err != nil {
		return "", err
	}
	defer z.Close()
	// Only the portable controller may be replaced. Ignore every other path:
	// user configuration, browser data, connectors and profiles remain local.
	expected := strings.TrimSuffix(asset.name, ".zip") + "/ant-chrome.exe"
	var program *zip.File
	for _, entry := range z.File {
		if entry.Name != expected {
			continue
		}
		if program != nil || entry.UncompressedSize64 < 2 || entry.UncompressedSize64 > maxUpdateSize || !entry.Mode().IsRegular() {
			return "", errors.New("发布包中的主程序无效")
		}
		program = entry
	}
	if program == nil {
		return "", errors.New("发布包中没有匹配的主程序")
	}
	stream, err := program.Open()
	if err != nil {
		return "", err
	}
	defer stream.Close()
	path := filepath.Join(folder, "next.exe")
	out, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
	if err != nil {
		return "", err
	}
	hash.Reset()
	n, e = io.Copy(io.MultiWriter(out, hash), io.LimitReader(stream, maxUpdateSize+1))
	if err = out.Close(); err != nil {
		return "", err
	}
	if e != nil || n != int64(program.UncompressedSize64) {
		return "", errors.New("主程序提取失败")
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}
