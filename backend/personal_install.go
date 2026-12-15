package backend

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"ant-chrome/backend/internal/database"
	"github.com/google/uuid"
)

const (
	updateProbe = "--personal-update-probe"
	updateRun   = "--personal-update-install"
	updateAck   = "--personal-update-ready"
)

func (a *App) PersonalUpdateCancel() bool {
	a.personal.mu.Lock()
	defer a.personal.mu.Unlock()
	if a.personal.updateCancel == nil {
		return false
	}
	a.personal.updateCancel()
	return true
}

func (a *App) PersonalUpdateInstall(expected string) (err error) {
	if !a.personalUpdateAllowed() || a.ctx == nil {
		return errors.New("仅支持个人版 Windows x64 便携安装")
	}
	if !a.maintenanceMu.TryLock() {
		return errMaintenance
	}
	defer a.maintenanceMu.Unlock()
	if backupPathExists(a.resolveAppPath(".ant-restore")) {
		return errors.New("请先完成或取消待恢复任务")
	}
	a.reconcileProfileRuntimeFromGateway()
	release, err := a.personal.gate.pauseWhenIdle("正在安装个人版更新")
	if err != nil {
		return err
	}
	started := false
	ctx, cancel := context.WithTimeout(a.updateContext(a.ctx), 16*time.Minute)
	a.personal.mu.Lock()
	a.personal.updateCancel = cancel
	a.personal.mu.Unlock()
	defer func() {
		a.personal.mu.Lock()
		a.personal.updateCancel = nil
		a.personal.mu.Unlock()
		defer cancel()
		if !started {
			release()
			if errors.Is(ctx.Err(), context.Canceled) {
				err = errors.New("已取消下载，原程序未更改")
				return
			}
			if err != nil {
				a.notify("update", "error", "在线更新未完成", "控制器尚未替换。请检查网络、版本和空闲空间后重试。", updateDest)
			}
		}
	}()
	asset, err := fetchPersonalRelease(ctx)
	if err != nil {
		return err
	}
	newer, err := personalNewer(asset.version, a.appVersion())
	if err != nil || !newer || asset.version != expected {
		return errors.New("版本已变化，请重新检查更新")
	}
	job := uuid.NewString()
	folder := a.resolveAppPath(filepath.Join("backups", "updates", job))
	if err = a.checkBackupFolder(folder); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(folder), 0700); err != nil {
		return err
	}
	if err = os.Mkdir(folder, 0700); err != nil {
		return err
	}
	defer func() {
		if !started {
			_ = os.RemoveAll(folder)
		}
	}()
	hash, err := downloadController(ctx, asset, folder, &updateProgress{ctx: a.ctx, total: asset.size})
	if err != nil {
		return err
	}
	old := a.resolveAppPath("ant-chrome.exe")
	oldHash, err := backupSHA256File(old)
	if err != nil {
		return err
	}
	helper := filepath.Join(folder, "previous.exe")
	if err = backupCopyFile(old, helper); err != nil {
		return err
	}
	if !sameProgram(helper, oldHash) {
		return errors.New("旧版控制器备份校验失败")
	}
	if err = a.db.Snapshot(filepath.Join(folder, "app.db")); err != nil {
		return err
	}
	if err = backupCopyFile(a.resolveAppPath("config.yaml"), filepath.Join(folder, "config.yaml")); err != nil {
		return err
	}
	if err = probePersonalBuild(ctx, folder, asset.version, hash); err != nil {
		return err
	}
	a.personal.mu.Lock()
	a.personal.updateCancel = nil
	a.personal.mu.Unlock()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	// The original controller must exit before its executable can be replaced.
	cmd := exec.Command(helper, updateRun, strconv.Itoa(os.Getpid()), asset.version, hash, oldHash)
	cmd.Dir = folder
	hideWindow(cmd)
	if err = cmd.Start(); err != nil {
		return err
	}
	started = true
	_ = cmd.Process.Release()
	go a.ForceQuit()
	return nil
}
func sameProgram(path, expected string) bool {
	st, err := os.Lstat(path)
	if err != nil || !st.Mode().IsRegular() {
		return false
	}
	h, err := backupSHA256File(path)
	return err == nil && h == expected
}
func probePersonalBuild(ctx context.Context, folder, version, sha string) error {
	program := filepath.Join(folder, "next.exe")
	if !sameProgram(program, sha) {
		return errors.New("新版程序校验失败")
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, program, updateProbe, version)
	cmd.Dir = folder
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		return errors.New("新版启动预检未通过，已保留当前版本")
	}
	if v, err := os.ReadFile(filepath.Join(folder, "tested")); err != nil || string(v) != version {
		return errors.New("新版本不支持安全更新，请手动升级")
	}
	return nil
}

// Helper actions are recognized before Wails startup, only in the per-update
// directory of this portable installation. No path is accepted from the CLI.
func updatePaths(exe, basename string) (root, folder string, err error) {
	bad := errors.New("不是个人版更新目录")
	if !strings.EqualFold(filepath.Base(exe), basename) {
		return "", "", bad
	}
	folder = filepath.Dir(exe)
	token := filepath.Base(folder)
	if id, e := uuid.Parse(token); e != nil || id.String() != token {
		return "", "", bad
	}
	updates := filepath.Dir(folder)
	backups := filepath.Dir(updates)
	if filepath.Base(updates) != "updates" || filepath.Base(backups) != "backups" {
		return "", "", bad
	}
	for _, p := range []string{folder, updates, backups} {
		st, e := os.Lstat(p)
		if e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return "", "", bad
		}
	}
	return filepath.Dir(backups), folder, nil
}
func RunPersonalUpdateHelper(args []string, build string) (bool, error) {
	if len(args) == 0 || (args[0] != updateRun && args[0] != updateProbe) {
		return false, nil
	}
	exe, err := os.Executable()
	if err != nil {
		return true, err
	}
	if args[0] == updateProbe {
		_, folder, e := updatePaths(exe, "next.exe")
		if e != nil {
			return true, e
		}
		if len(args) != 2 || build != args[1] {
			return true, errors.New("更新包版本不匹配")
		}
		return true, preflightDatabase(folder, build)
	}
	root, folder, e := updatePaths(exe, "previous.exe")
	if e != nil {
		return true, e
	}
	if len(args) != 5 {
		return true, errors.New("无效更新参数")
	}
	pid, e := strconv.Atoi(args[1])
	if e != nil || pid <= 0 {
		return true, errors.New("无效的控制器编号")
	}
	newer, e := personalNewer(args[2], build)
	if e != nil || !newer || !sameProgram(exe, args[4]) {
		return true, errors.New("不能安装未知或较旧的版本")
	}
	if err = waitPersonalController(pid); err != nil {
		return true, err
	}
	return true, replaceController(root, folder, args[2], args[3], args[4], startUpdatedBuild, startRetainedBuild)
}
func preflightDatabase(folder, version string) error {
	src := filepath.Join(folder, "app.db")
	if err := database.VerifyImage(src); err != nil {
		return err
	}
	scratch, err := os.MkdirTemp(folder, "probe-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(scratch)
	clone := filepath.Join(scratch, "app.db")
	if err = backupCopyFile(src, clone); err != nil {
		return err
	}
	db, err := database.NewDB(clone)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = db.MigrateWithBackup(scratch); err != nil {
		return err
	}
	if err = database.VerifyImage(clone); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(folder, "tested"), []byte(version), 0600)
}
func replaceController(root, folder, version, nextHash, oldHash string, launch func(string, string, string) error, restart func(string) error) error {
	live := filepath.Join(root, "ant-chrome.exe")
	prev := filepath.Join(folder, "previous.exe")
	next := filepath.Join(folder, "next.exe")
	if !sameProgram(live, oldHash) || !sameProgram(prev, oldHash) || !sameProgram(next, nextHash) {
		return errors.New("安装文件已改变，未覆盖")
	}
	if v, e := os.ReadFile(filepath.Join(folder, "tested")); e != nil || string(v) != version {
		return errors.New("更新未预检")
	}
	// At this point the previous controller has exited. Include writes made
	// between the original preflight snapshot and shutdown in any rollback.
	if err := sealUpdateState(root, folder); err != nil {
		_ = restart(root)
		return fmt.Errorf("保存退出时的数据库和配置失败，未安装更新: %w", err)
	}
	if err := os.Rename(next, live); err != nil {
		_ = restart(root)
		return err
	}
	rollback := func(reason error) error {
		// Only restore a controller that belongs to this exact job. Keep the
		// database backup and original executable together for manual recovery.
		if !sameProgram(live, nextHash) || !sameProgram(prev, oldHash) {
			return reason
		}
		if e := restoreSealedState(root, folder); e != nil {
			return fmt.Errorf("恢复旧版数据失败，已保留程序与快照: %w", e)
		}
		if err := backupCopyFile(prev, live); err != nil {
			return fmt.Errorf("恢复旧版失败: %w", err)
		}
		_ = os.WriteFile(filepath.Join(folder, "rolled-back"), []byte("startup failed"), 0600)
		_ = restart(root)
		return reason
	}
	if err := launch(root, folder, version); err != nil {
		if errors.Is(err, errUpdateStillRunning) {
			return err
		}
		return rollback(err)
	}
	return nil
}

var errUpdateStillRunning = errors.New("启动确认超时，保留运行中的程序和完整备份")

func startUpdatedBuild(root, folder, version string) error {
	live := filepath.Join(root, "ant-chrome.exe")
	cmd := exec.Command(live, updateAck, filepath.Base(folder))
	cmd.Dir = root
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	tick := time.NewTicker(300 * time.Millisecond)
	defer tick.Stop()
	timeout := time.NewTimer(2 * time.Minute)
	defer timeout.Stop()
	ready := func() bool {
		v, e := os.ReadFile(filepath.Join(folder, "ready"))
		return e == nil && string(v) == version
	}
	for {
		select {
		case <-exited:
			if ready() {
				return nil
			}
			return errors.New("新版启动未完成，已尝试恢复上一个程序")
		case <-tick.C:
			if ready() {
				return nil
			}
		case <-timeout.C: // Never terminate a live controller.
			return errUpdateStillRunning
		}
	}
}
func startRetainedBuild(root string) error {
	cmd := exec.Command(filepath.Join(root, "ant-chrome.exe"))
	cmd.Dir = root
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}

func (a *App) acknowledgeUpdate() {
	if len(os.Args) != 3 || os.Args[1] != updateAck {
		return
	}
	job := os.Args[2]
	if id, e := uuid.Parse(job); e != nil || id.String() != job {
		return
	}
	folder := a.resolveAppPath(filepath.Join("backups", "updates", job))
	if _, _, e := updatePaths(filepath.Join(folder, "previous.exe"), "previous.exe"); e != nil {
		return
	}
	if v, e := os.ReadFile(filepath.Join(folder, "tested")); e != nil || string(v) != a.appVersion() {
		return
	}
	if err := os.WriteFile(filepath.Join(folder, "ready"), []byte(a.appVersion()), 0600); err == nil {
		a.notify("update", "success", "已更新至 "+a.appVersion(), "旧版程序与升级前数据库保存在 backups/updates。", updateDest)
	}
}
