package backend

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"ant-chrome/backend/internal/browser"
	"ant-chrome/backend/internal/config"
	"ant-chrome/backend/internal/database"
	"ant-chrome/backend/internal/localbackup"
	"github.com/google/uuid"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type BackupPlan struct {
	Directory   string   `json:"directory"`
	Daily       bool     `json:"daily"`
	DailyTime   string   `json:"dailyTime"`
	EveryDays   int      `json:"everyDays"`
	Weekly      bool     `json:"weekly"`
	Weekday     int      `json:"weekday"`
	WeeklyTime  string   `json:"weeklyTime"`
	ProfileIDs  []string `json:"profileIds"`
	KeepLight   int      `json:"keepLight"`
	KeepFull    int      `json:"keepFull"`
	MaxGB       int      `json:"maxGB"`
	DailySince  string   `json:"dailySince"`
	WeeklySince string   `json:"weeklySince"`
}
type BackupHistory struct {
	Problem   string               `json:"problem"`
	Plan      BackupPlan           `json:"plan"`
	Records   []localbackup.Record `json:"records"`
	LastLight string               `json:"lastLight"`
	LastFull  string               `json:"lastFull"`
	Active    string               `json:"active"`
	Pending   string               `json:"pending"`
}
type archiveProfile struct {
	Value        browser.Profile `json:"value"`
	Folder       string          `json:"folder"`
	HasData      bool            `json:"hasData"`
	ExtensionIDs []string        `json:"extensionIds"`
	Configured   bool            `json:"configured"`
}

const backupDest = "/maintenance/backups"

func (a *App) localPlan() (BackupPlan, error) {
	s := BackupPlan{Directory: a.resolveAppPath("backups"), DailyTime: "02:00", EveryDays: 1, Weekday: 0, WeeklyTime: "03:00", KeepLight: 7, KeepFull: 2, MaxGB: 20, ProfileIDs: []string{}}
	err := a.readOption("backup.plan", &s)
	return s, err
}
func (a *App) LocalBackupChooseDirectory() (string, error) {
	if a.ctx == nil {
		return "", errors.New("窗口未就绪")
	}
	return runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{Title: "选择本地备份目录"})
}

func (a *App) checkBackupFolder(folder string) error {
	if !filepath.IsAbs(folder) {
		return errors.New("请选择绝对路径")
	}
	if strings.HasPrefix(folder, "\\\\") {
		return errors.New("仅支持本地备份目录")
	}
	for _, protected := range []string{a.appDataDir(), a.appChromeDir(), a.backupResolveUserDataRoot(a.config), a.resolveAppPath("webview"), a.resolveAppPath("temp")} {
		if backupPathWithin(folder, protected) {
			return errors.New("备份目录不能放在浏览器数据、内核或临时目录内")
		}
	}
	for p := folder; filepath.Dir(p) != p; p = filepath.Dir(p) {
		if info, err := os.Lstat(p); err == nil && (info.Mode()&os.ModeSymlink != 0 || !info.IsDir()) {
			return errors.New("请选择本地普通目录，不能经过链接或文件")
		}
	}
	return nil
}
func (a *App) LocalBackupSavePlan(p BackupPlan) error {
	if !a.maintenanceMu.TryLock() {
		return errors.New("维护操作正在进行，请稍后保存")
	}
	defer a.maintenanceMu.Unlock()
	p.Directory = filepath.Clean(strings.TrimSpace(p.Directory))
	for _, t := range []string{p.DailyTime, p.WeeklyTime} {
		if _, err := time.Parse("15:04", t); err != nil || len(t) != 5 {
			return errors.New("请使用 24 小时时间格式")
		}
	}
	if p.Weekday < 0 || p.Weekday > 6 || p.EveryDays < 1 || p.EveryDays > 90 || p.KeepLight < 1 || p.KeepLight > 365 || p.KeepFull < 1 || p.KeepFull > 100 || p.MaxGB < 1 || p.MaxGB > 10000 {
		return errors.New("请检查日期、份数及容量上限")
	}
	if err := a.checkBackupFolder(p.Directory); err != nil {
		return err
	}
	if len(p.ProfileIDs) > 0 {
		active, err := a.browserMgr.ProfileDAO.List()
		if err != nil {
			return err
		}
		known := map[string]bool{}
		for _, item := range active {
			known[item.ProfileId] = true
		}
		for _, id := range p.ProfileIDs {
			if !known[id] {
				return errors.New("请选择有效且不重复的实例")
			}
			delete(known, id)
		}
	}
	if err := os.MkdirAll(p.Directory, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(p.Directory, ".ant-write-")
	if err != nil {
		return err
	}
	f.Close()
	os.Remove(f.Name())
	old, err := a.localPlan()
	if err != nil {
		return err
	}
	now := time.Now().Format(time.RFC3339Nano)
	p.DailySince, p.WeeklySince = old.DailySince, old.WeeklySince
	if !old.Daily || old.DailyTime != p.DailyTime || old.EveryDays != p.EveryDays || p.DailySince == "" {
		p.DailySince = now
	}
	if !old.Weekly || old.WeeklyTime != p.WeeklyTime || old.Weekday != p.Weekday || p.WeeklySince == "" {
		p.WeeklySince = now
	}
	return a.writeOption("backup.plan", p)
}

func archivePath(root, id string) (string, error) {
	if len(id) != 36 {
		return "", errors.New("备份编号无效")
	}
	if u, err := uuid.Parse(id); err != nil || u.String() != id {
		return "", errors.New("备份编号无效")
	}
	return filepath.Join(root, "ant-"+id+".zip"), nil
}
func (a *App) backupHistory(p BackupPlan) ([]localbackup.Record, error) {
	records := []localbackup.Record{}
	if err := a.checkBackupFolder(p.Directory); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(p.Directory)
	if errors.Is(err, os.ErrNotExist) {
		return records, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".zip") || !strings.HasPrefix(e.Name(), "ant-") {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(e.Name(), "ant-"), ".zip")
		path, err := archivePath(p.Directory, id)
		if err != nil {
			continue
		}
		info, err := os.Stat(path)
		if err != nil {
			continue
		}
		var r localbackup.Record
		var cached backupReceipt
		if err = a.readOption("backup.receipt."+id, &cached); err == nil && cached.Record.ID == id && cached.Location == path && cached.Record.Size == info.Size() && cached.Modified == info.ModTime().UnixNano() {
			r = cached.Record
		} else {
			z, m, err := localbackup.Open(path)
			if err != nil || m.Record.ID != id {
				if z != nil {
					z.Close()
				}
				r = localbackup.Record{ID: id, Name: "需要检查的备份", Kind: "invalid", Size: info.Size(), CreatedAt: info.ModTime().Format(time.RFC3339)}
			} else {
				z.Close()
				r = m.Record
			}
		}
		records = append(records, r)
	}
	sort.Slice(records, func(i, j int) bool { return records[i].CreatedAt > records[j].CreatedAt })
	return records, nil
}
func (a *App) LocalBackupHistory() (BackupHistory, error) {
	var state BackupHistory
	p, err := a.localPlan()
	if err != nil {
		return state, err
	}
	state.Plan = p
	state.Records, err = a.backupHistory(p)
	if err != nil {
		state.Problem = "当前目录不可用，请在备份计划里重新选择本地目录。"
		state.Records = []localbackup.Record{}
	}
	_ = a.readOption("backup.last.light", &state.LastLight)
	_ = a.readOption("backup.last.full", &state.LastFull)
	a.personal.mu.Lock()
	state.Active = a.personal.backupActive
	a.personal.mu.Unlock()
	if backupPathExists(a.resolveAppPath(".ant-restore/pending.json")) {
		state.Pending = "恢复已准备，完全退出控制器并重新打开后应用"
	}
	return state, nil
}

func (a *App) backupProgress(phase string, n, total int) {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "personal:backup", map[string]any{"phase": phase, "done": n, "total": total})
	}
}

func (a *App) LocalBackupCreate(kind string, profileIDs []string) (localbackup.Record, error) {
	return a.makeBackup(context.Background(), kind, profileIDs, false)
}

type backupReceipt struct {
	Record   localbackup.Record
	Location string
	Modified int64
	SHA256   string
}

var errNeedsIdle = errors.New("请先停止需要备份的浏览器实例，备份不会强制关窗")
var errMaintenance = errors.New("其他维护操作正在进行，请稍后再试")

func (a *App) makeBackup(ctx context.Context, kind string, ids []string, auto bool) (result localbackup.Record, err error) {
	if !a.maintenanceMu.TryLock() {
		return result, errMaintenance
	}
	defer a.maintenanceMu.Unlock()
	if kind != "light" && kind != "full" && kind != "profiles" {
		return result, errors.New("请选择备份类型")
	}
	if a.db == nil || a.browserMgr == nil {
		return result, errors.New("控制器尚未准备好")
	}
	p, err := a.localPlan()
	if err != nil {
		return result, err
	}
	if auto && ((kind == "light" && !p.Daily) || (kind != "light" && !p.Weekly)) {
		return result, errMaintenance
	}
	if err = a.checkBackupFolder(p.Directory); err != nil {
		return result, err
	}
	if err = os.MkdirAll(p.Directory, 0700); err != nil {
		return result, err
	}
	if kind != "light" {
		a.reconcileProfileRuntimeFromGateway()
		release, busy := a.personal.gate.pauseForBackup(kind, ids)
		if busy != nil {
			return result, errNeedsIdle
		}
		defer release()
	}
	name := map[string]string{"light": "轻量备份", "full": "完整备份", "profiles": "指定实例备份"}[kind]
	a.personal.mu.Lock()
	a.personal.backupActive = name
	a.personal.mu.Unlock()
	defer func() {
		a.personal.mu.Lock()
		a.personal.backupActive = ""
		a.personal.mu.Unlock()
		a.backupProgress("idle", 0, 0)
		if err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, errNeedsIdle) {
			a.notify("backup", "error", name+"失败", "请检查目录权限、剩余空间和文件占用。原有备份已保留。", backupDest)
		}
	}()
	stage, err := os.MkdirTemp(p.Directory, ".ant-building-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(stage)
	a.backupProgress("collecting", 0, 0)
	sources, count, err := a.collectLocalBackup(ctx, stage, kind, ids)
	if err != nil {
		return result, err
	}
	now := time.Now()
	record := localbackup.Record{ID: uuid.NewString(), Name: name, Kind: kind, CreatedAt: now.Format(time.RFC3339Nano), Automatic: auto, AppVersion: a.version, Count: count}
	path, _ := archivePath(p.Directory, record.ID)
	result, err = localbackup.Create(ctx, path, record, sources, a.backupProgress)
	if err != nil {
		return result, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return result, err
	}
	receipt := backupReceipt{Record: result, Location: path, Modified: info.ModTime().UnixNano()}
	if auto {
		receipt.SHA256, err = backupSHA256File(path)
		if err != nil {
			return result, err
		}
	}
	if err = a.writeOption("backup.receipt."+record.ID, receipt); err != nil {
		return result, err
	}
	if auto {
		key := "full"
		if kind == "light" {
			key = "light"
		}
		if err = a.writeOption("backup.last."+key, record.CreatedAt); err != nil {
			return result, err
		}
		a.pruneLocalBackups(p, result.ID)
	}
	a.notify("backup", "success", name+"已完成", fmt.Sprintf("已校验 %d 个文件 · %d 个实例", result.Files, count), backupDest)
	return result, nil
}

func (a *App) collectLocalBackup(ctx context.Context, stage, kind string, ids []string) ([]localbackup.Source, int, error) {
	var sources []localbackup.Source
	var profiles []*browser.Profile
	var err error
	if kind != "profiles" {
		dbPath := filepath.Join(stage, "app.db")
		if err = a.db.Snapshot(dbPath); err != nil {
			return nil, 0, err
		}
		sources = append(sources, localbackup.Source{Path: dbPath, Name: "data/app.db"})
		cfgPath := a.resolveAppPath("config.yaml")
		if !backupPathExists(cfgPath) {
			cfgPath = filepath.Join(stage, "config.yaml")
			if err = config.DefaultConfig().Save(cfgPath); err != nil {
				return nil, 0, err
			}
		}
		sources = append(sources, localbackup.Source{Path: cfgPath, Name: "config.yaml"})
		snapshot, e := database.NewDB(dbPath)
		if e != nil {
			return nil, 0, e
		}
		profiles, err = browser.NewSQLiteProfileDAO(snapshot.GetConn()).List()
		if e = snapshot.Close(); e != nil {
			return nil, 0, e
		}
		if err != nil {
			return nil, 0, err
		}
	} else {
		if len(ids) == 0 {
			return nil, 0, errors.New("至少选择一个实例")
		}
		for _, id := range normalizeProfilePackageIDs(ids) {
			p, e := a.browserMgr.ProfileDAO.GetById(id)
			if e != nil || p.DeletedAt != "" {
				return nil, 0, errors.New("选中的实例不存在或已移入回收站")
			}
			profiles = append(profiles, p)
		}
		if len(profiles) == 0 {
			return nil, 0, errors.New("没有有效实例")
		}
	}
	if kind == "full" {
		dbPath := a.backupResolveDBPath(a.config)
		entries, e := localbackup.Tree(ctx, a.appDataDir(), "data", func(rel string) bool {
			if rel == "." {
				return false
			}
			switch strings.SplitN(rel, "/", 2)[0] {
			case "_xray", "_singbox", "_mihomo", "_gateway", "logs", "db-backups":
				return true
			}
			f := filepath.Join(a.appDataDir(), filepath.FromSlash(rel))
			return backupShouldSkipAppDBFile(rel) || backupSamePath(f, dbPath) || backupSamePath(f, dbPath+"-wal") || backupSamePath(f, dbPath+"-shm")
		})
		if e != nil {
			return nil, 0, e
		}
		sources = append(sources, entries...)
	}
	manifest := make([]archiveProfile, 0, len(profiles))
	a.browserMgr.Mutex.Lock()
	defer a.browserMgr.Mutex.Unlock()
	for _, p := range profiles {
		if active := a.browserMgr.Profiles[p.ProfileId]; kind != "light" && active != nil && active.Running {
			return nil, 0, errNeedsIdle
		}
		meta := archiveProfile{Value: *p}
		if a.browserMgr.ExtensionDAO != nil {
			settings, e := a.browserMgr.ExtensionDAO.GetProfileSettings(p.ProfileId)
			if e != nil {
				return nil, 0, e
			}
			meta.ExtensionIDs = settings.ExtensionIDs
			meta.Configured = settings.Configured
		}
		if kind != "light" {
			if !localbackup.SafeName(p.ProfileId) || strings.Contains(p.ProfileId, "/") {
				return nil, 0, errors.New("实例编号不适合备份")
			}
			dir := a.browserMgr.ResolveUserDataDir(p)
			if info, e := os.Stat(dir); e == nil && info.IsDir() {
				meta.HasData = true
				if kind == "full" && backupPathWithin(dir, a.appDataDir()) {
					rel, e := filepath.Rel(a.appDataDir(), dir)
					if e != nil || rel == "." {
						return nil, 0, errors.New("实例数据目录不独立")
					}
					meta.Folder = "data/" + filepath.ToSlash(rel)
				} else {
					if backupPathWithin(stage, dir) {
						return nil, 0, errors.New("备份目录位于实例目录内")
					}
					meta.Folder = "profiles/" + p.ProfileId
					entries, e := localbackup.Tree(ctx, dir, meta.Folder, nil)
					if e != nil {
						return nil, 0, e
					}
					sources = append(sources, entries...)
				}
			} else if e != nil && !os.IsNotExist(e) {
				return nil, 0, e
			}
		}
		manifest = append(manifest, meta)
	}
	b, err := json.Marshal(manifest)
	if err != nil {
		return nil, 0, err
	}
	index := filepath.Join(stage, "profiles.json")
	if err = os.WriteFile(index, b, 0600); err != nil {
		return nil, 0, err
	}
	sources = append(sources, localbackup.Source{Path: index, Name: "profiles.json"})
	return sources, len(profiles), nil
}
