package backend

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ant-chrome/backend/internal/browser"
	"ant-chrome/backend/internal/config"
	"ant-chrome/backend/internal/database"
	"ant-chrome/backend/internal/localbackup"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type LocalRestoreRow struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	HasData    bool   `json:"hasData"`
	Conflict   bool   `json:"conflict"`
	CanReplace bool   `json:"canReplace"`
}
type LocalRestorePreview struct {
	Record        localbackup.Record `json:"record"`
	Token         string             `json:"token"`
	Rows          []LocalRestoreRow  `json:"rows"`
	CanRestoreAll bool               `json:"canRestoreAll"`
}
type LocalRestoreChoice struct {
	ID     string `json:"id"`
	Action string `json:"action"`
	Name   string `json:"name"`
}

func (a *App) LocalBackupPickArchive() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口尚未就绪")
	}
	file, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{Title: "选择本地备份", Filters: []runtime.FileFilter{{DisplayName: "个人版 2.4 备份", Pattern: "*.zip"}}})
	if file == "" || err != nil {
		return "", err
	}
	a.personal.mu.Lock()
	a.personal.externalBackup = file
	a.personal.mu.Unlock()
	return "picked", nil
}
func (a *App) localArchivePath(id string) (string, error) {
	if id == "picked" {
		a.personal.mu.Lock()
		defer a.personal.mu.Unlock()
		if a.personal.externalBackup == "" {
			return "", errors.New("请重新选择备份文件")
		}
		return a.personal.externalBackup, nil
	}
	plan, err := a.localPlan()
	if err != nil {
		return "", err
	}
	if err = a.checkBackupFolder(plan.Directory); err != nil {
		return "", err
	}
	return archivePath(plan.Directory, id)
}
func (a *App) LocalBackupVerify(id string) (localbackup.Record, error) {
	if !a.maintenanceMu.TryLock() {
		return localbackup.Record{}, errMaintenance
	}
	defer a.maintenanceMu.Unlock()
	defer a.backupProgress("idle", 0, 0)
	file, err := a.localArchivePath(id)
	if err != nil {
		return localbackup.Record{}, err
	}
	m, err := localbackup.Verify(context.Background(), file, "", a.backupProgress)
	if err != nil {
		return localbackup.Record{}, err
	}
	return m.Record, nil
}

func archiveIndex(file string) (localbackup.Record, []archiveProfile, error) {
	z, m, err := localbackup.Open(file)
	if err != nil {
		return m.Record, nil, err
	}
	defer z.Close()
	var profiles []archiveProfile
	for _, it := range z.File {
		if it.Name != "profiles.json" {
			continue
		}
		if it.UncompressedSize64 > 64<<20 {
			return m.Record, nil, errors.New("实例索引超过大小限制")
		}
		f, e := it.Open()
		if e != nil {
			return m.Record, nil, e
		}
		b, e := io.ReadAll(io.LimitReader(f, 64<<20))
		f.Close()
		if e != nil || json.Unmarshal(b, &profiles) != nil || len(profiles) != m.Record.Count {
			return m.Record, nil, errors.New("实例索引不完整")
		}
	}
	seen := map[string]bool{}
	for _, p := range profiles {
		id := p.Value.ProfileId
		if id == "" || seen[id] || strings.TrimSpace(p.Value.ProfileName) == "" {
			return m.Record, nil, errors.New("实例索引冲突")
		}
		seen[id] = true
		if p.HasData && (!localbackup.SafeName(p.Folder) || !(strings.HasPrefix(p.Folder, "profiles/") || strings.HasPrefix(p.Folder, "data/"))) {
			return m.Record, nil, errors.New("备份实例路径无效")
		}
	}
	return m.Record, profiles, nil
}
func restoreTarget(list []*browser.Profile, p browser.Profile) (target *browser.Profile, ambiguous bool) {
	for _, item := range list {
		if item.ProfileId == p.ProfileId {
			return item, false
		}
	}
	for _, item := range list {
		if strings.EqualFold(strings.TrimSpace(item.ProfileName), strings.TrimSpace(p.ProfileName)) {
			if target != nil {
				return nil, true
			}
			target = item
		}
	}
	return target, false
}
func (a *App) portableRestoreReady() bool {
	return backupSamePath(a.backupResolveDBPath(a.config), a.resolveAppPath("data/app.db")) && backupSamePath(a.backupResolveUserDataRoot(a.config), a.appDataDir())
}

func restorePreviewToken(digest string, current []*browser.Profile) string {
	// Hash the conflict targets too. A different same-name row must never be
	// moved to trash on the strength of a stale preview.
	h := sha256.New()
	_, _ = h.Write([]byte(digest))
	enc := json.NewEncoder(h)
	for _, p := range current {
		_ = enc.Encode([]string{p.ProfileId, p.ProfileName, p.UserDataDir, p.UpdatedAt})
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func (a *App) LocalBackupPreview(id string) (LocalRestorePreview, error) {
	preview := LocalRestorePreview{Rows: []LocalRestoreRow{}}
	file, err := a.localArchivePath(id)
	if err != nil {
		return preview, err
	}
	rec, records, err := archiveIndex(file)
	if err != nil {
		return preview, err
	}
	if id != "picked" && rec.ID != id {
		return preview, errors.New("备份编号不匹配")
	}
	preview.Record = rec
	preview.Token, err = backupSHA256File(file)
	if err != nil {
		return preview, err
	}
	current, err := a.browserMgr.ProfileDAO.List()
	if err != nil {
		return preview, err
	}
	preview.Token = restorePreviewToken(preview.Token, current)
	preview.CanRestoreAll = rec.Kind != "profiles" && a.portableRestoreReady()
	for _, row := range records {
		p := row.Value
		old, dup := restoreTarget(current, p)
		if row.HasData && !strings.HasPrefix(row.Folder, "data/") {
			preview.CanRestoreAll = false
		}
		preview.Rows = append(preview.Rows, LocalRestoreRow{p.ProfileId, p.ProfileName, row.HasData, dup || old != nil, !dup && old != nil && row.HasData})
	}
	return preview, nil
}

func (a *App) LocalBackupRestore(id, token string, all bool, choices []LocalRestoreChoice) (string, error) {
	if !a.maintenanceMu.TryLock() {
		return "", errMaintenance
	}
	defer a.maintenanceMu.Unlock()
	a.reconcileProfileRuntimeFromGateway()
	release, err := a.personal.gate.pauseWhenIdle("正在准备恢复，暂时不能启动实例")
	if err != nil {
		return "", err
	}
	keepPaused := false
	defer func() {
		if !keepPaused {
			release()
		}
	}()
	defer a.backupProgress("idle", 0, 0)
	file, err := a.localArchivePath(id)
	if err != nil {
		return "", err
	}
	rec, records, err := archiveIndex(file)
	if err != nil {
		return "", err
	}
	digest, err := backupSHA256File(file)
	if err != nil {
		return "", err
	}
	current, err := a.browserMgr.ProfileDAO.List()
	if err != nil {
		return "", err
	}
	if restorePreviewToken(digest, current) != token {
		return "", errors.New("备份或实例列表已更改，请重新预览")
	}
	if id != "picked" && rec.ID != id {
		return "", errors.New("备份编号不匹配")
	}
	if rec.Kind == "light" && !all {
		return "", errors.New("轻量包没有独立浏览器目录")
	}
	if all && (rec.Kind == "profiles" || !a.portableRestoreReady()) {
		return "", errors.New("当前存储路径仅支持按实例恢复")
	}
	if backupPathExists(a.resolveAppPath(".ant-restore")) {
		return "", errors.New("已有待恢复任务，请先完成或取消")
	}
	staging, err := os.MkdirTemp(a.appStateRootAbs(), ".prepare-restore-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(staging)
	dest := filepath.Join(staging, "ready")
	var pick func(string) bool
	if !all {
		selected := map[string]bool{}
		for _, item := range choices {
			if item.Action != "skip" {
				selected[item.ID] = true
			}
		}
		var prefixes []string
		for _, p := range records {
			if selected[p.Value.ProfileId] && p.HasData {
				prefixes = append(prefixes, p.Folder+"/")
			}
		}
		if len(prefixes) == 0 {
			return "", errors.New("请选择至少一个有数据目录的实例")
		}
		pick = func(path string) bool {
			for _, prefix := range prefixes {
				if strings.HasPrefix(path, prefix) {
					return true
				}
			}
			return false
		}
	}
	if _, err = localbackup.VerifySelected(context.Background(), file, dest, a.backupProgress, pick); err != nil {
		return "", err
	}
	if h, e := backupSHA256File(file); e != nil || h != digest {
		return "", errors.New("备份在解压时发生变化，已中止")
	}
	if all {
		if err = prepareRestoreSwitch(staging, a.appStateRootAbs(), rec.Kind, records); err != nil {
			return "", err
		}
		keepPaused = true
		a.personal.mu.Lock()
		a.personal.resumeAfterCancel = release
		a.personal.mu.Unlock()
		a.notify("backup", "warning", "恢复包已校验", "请完全退出控制器再重新打开。重启前可从备份管理取消。", backupDest)
		return "恢复已准备。请完全退出控制器并重新打开，旧数据会保留在恢复前备份目录。", nil
	}
	n, err := a.restorePickedProfiles(dest, records, choices, digest, token)
	if err != nil {
		return "", err
	}
	message := fmt.Sprintf("已恢复 %d 个实例。被替换的原实例保留在回收站。", n)
	a.notify("backup", "success", "恢复完成", message, backupDest)
	return message, nil
}

func (a *App) LocalBackupCancelRestore() error {
	if !a.maintenanceMu.TryLock() {
		return errMaintenance
	}
	defer a.maintenanceMu.Unlock()
	a.personal.mu.Lock()
	defer a.personal.mu.Unlock()
	if a.personal.resumeAfterCancel == nil {
		return errors.New("没有可取消的待恢复任务")
	}
	path := a.resolveAppPath(".ant-restore")
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	a.personal.resumeAfterCancel()
	a.personal.resumeAfterCancel = nil
	return nil
}

func (a *App) restorePickedProfiles(root string, records []archiveProfile, choices []LocalRestoreChoice, digest, token string) (int, error) {
	m := a.browserMgr
	m.Mutex.Lock()
	defer m.Mutex.Unlock()
	dao, ok := m.ProfileDAO.(*browser.SQLiteProfileDAO)
	if !ok {
		return 0, errors.New("恢复需要 SQLite 数据库")
	}
	current, err := dao.List()
	if err != nil {
		return 0, err
	}
	if restorePreviewToken(digest, current) != token {
		return 0, errors.New("解压期间实例列表有变化，请重新预览")
	}
	byID := map[string]archiveProfile{}
	for _, p := range records {
		byID[p.Value.ProfileId] = p
	}
	var batch []browser.RestoreProfile
	seen := map[string]bool{}
	replaced := map[string]bool{}
	made := []string{}
	committed := false
	defer func() {
		if !committed {
			for _, dir := range made {
				_ = os.RemoveAll(dir)
			}
		}
	}()
	for _, pick := range choices {
		record, found := byID[pick.ID]
		if !found || seen[pick.ID] {
			return 0, errors.New("恢复列表包含重复或未知实例")
		}
		seen[pick.ID] = true
		if pick.Action == "skip" {
			continue
		}
		p := record.Value
		if !record.HasData || !localbackup.SafeName(record.Folder) {
			return 0, errors.New("备份缺少该实例的数据目录")
		}
		target, dup := restoreTarget(current, p)
		old := ""
		switch pick.Action {
		case "replace":
			if dup || target == nil || replaced[target.ProfileId] {
				return 0, errors.New("覆盖对象不唯一或已改变")
			}
			old = target.ProfileId
			if active := m.Profiles[old]; active == nil || active.Running {
				return 0, errors.New("仅能替换已停止的实例")
			}
			replaced[old] = true
		case "copy":
			if name := strings.TrimSpace(pick.Name); name != "" {
				p.ProfileName = name
			} else if target != nil || dup {
				p.ProfileName += "（恢复副本）"
			}
		default:
			return 0, errors.New("未知恢复操作")
		}
		p.ProfileId = uuid.NewString()
		p.UserDataDir = p.ProfileId
		p.Running = false
		p.Pid = 0
		p.DebugPort = 0
		p.DebugReady = false
		p.LastLaunchArgs = nil
		p.LaunchCode = ""
		p.DeletedAt = ""
		p.CreatedAt = time.Now().Format(time.RFC3339)
		p.UpdatedAt = p.CreatedAt
		// Keep a custom route intact; never guess a same-country replacement.
		if p.ProxyId != "" && p.ProxyId != "__direct__" {
			if match, exists := m.GetProxyByID(p.ProxyId); !exists || match.ProxyConfig != p.ProxyConfig {
				if p.ProxyConfig == "" {
					return 0, errors.New("请先恢复原始代理配置")
				}
				p.ProxyId = ""
				browser.ClearProfileProxyBinding(&p)
			}
		}
		folder := m.ResolveUserDataDir(&p)
		src := filepath.Join(root, filepath.FromSlash(record.Folder))
		if info, e := os.Stat(src); e != nil || !info.IsDir() {
			return 0, fmt.Errorf("实例 %s 的备份目录为空", p.ProfileName)
		}
		if err = os.MkdirAll(filepath.Dir(folder), 0700); err != nil {
			return 0, err
		}
		if err = os.Mkdir(folder, 0700); err != nil {
			return 0, err
		}
		made = append(made, folder)
		if err = backupSyncDir(src, folder, &backupMergeStats{}, nil); err != nil {
			return 0, err
		}
		batch = append(batch, browser.RestoreProfile{Profile: &p, PreviousID: old, Extensions: record.ExtensionIDs, Configured: record.Configured, SourceID: pick.ID})
	}
	if len(batch) == 0 {
		return 0, errors.New("请选择至少一个要恢复的实例")
	}
	if err = a.db.Snapshot(a.resolveAppPath("backups/upgrades/before-restore-" + uuid.NewString() + ".db")); err != nil {
		return 0, err
	}
	if err = dao.ImportCopies(batch); err != nil {
		return 0, err
	}
	committed = true
	for _, item := range batch {
		if item.PreviousID != "" {
			delete(m.Profiles, item.PreviousID)
		}
		m.Profiles[item.Profile.ProfileId] = item.Profile
		a.ensureProfileLaunchCode(item.Profile)
	}
	return len(batch), nil
}

// Validate both database health and portable path conventions before any live change.
func validatePortableConfig(root string) error {
	cfg, err := config.Load(filepath.Join(root, "config.yaml"))
	if err != nil {
		return err
	}
	if filepath.Clean(cfg.Database.SQLite.Path) != filepath.Join("data", "app.db") || filepath.Clean(cfg.Browser.UserDataRoot) != "data" {
		return errors.New("整库恢复仅支持便携目录 data/app.db，其他目录请按实例导入")
	}
	return database.VerifyImage(filepath.Join(root, "data", "app.db"))
}
