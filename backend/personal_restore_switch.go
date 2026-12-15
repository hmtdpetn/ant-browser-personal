package backend

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"ant-chrome/backend/internal/database"
	"ant-chrome/backend/internal/localbackup"
	"github.com/google/uuid"
)

// A switch is made only at controller startup, before any SQLite connection,
// browser process, HTTP listener or scheduled task can open the live files.
type restoreJournal struct {
	ID     string `json:"id"`
	Kind   string `json:"kind"`
	DB     string `json:"db"`
	Config string `json:"config"`
}

func (j restoreJournal) paths() (all, incoming []string) {
	if j.Kind == "full" {
		incoming = []string{"data", "config.yaml"}
		return incoming, incoming
	}
	incoming = []string{"data/app.db", "config.yaml"}
	return []string{"data/app.db-wal", "data/app.db-shm", "data/app.db-journal", "data/app.db", "config.yaml"}, incoming
}

func prepareRestoreSwitch(stage, root, kind string, profiles []archiveProfile) error {
	if kind != "full" && kind != "light" {
		return errors.New("不支持整库恢复")
	}
	ready := filepath.Join(stage, "ready")
	if err := validatePortableConfig(ready); err != nil {
		return err
	}
	file := filepath.Join(ready, "data", "app.db")
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		if backupPathExists(file + suffix) {
			return errors.New("数据库快照包含额外日志文件")
		}
	}
	if err := validateRestoreRows(file, filepath.Join(stage, "upgrade"), kind, profiles); err != nil {
		return err
	}
	return queueRestoreSwitch(stage, root, kind)
}

func queueRestoreSwitch(stage, root, kind string) error {
	ready := filepath.Join(stage, "ready")
	file := filepath.Join(ready, "data", "app.db")
	j := restoreJournal{ID: uuid.NewString(), Kind: kind}
	var err error
	if j.DB, err = backupSHA256File(file); err != nil {
		return err
	}
	if j.Config, err = backupSHA256File(filepath.Join(ready, "config.yaml")); err != nil {
		return err
	}
	raw, err := json.Marshal(j)
	if err != nil {
		return err
	}
	if err = os.WriteFile(filepath.Join(stage, "pending.json"), raw, 0600); err != nil {
		return err
	}
	return os.Rename(stage, filepath.Join(root, ".ant-restore"))
}

func validateRestoreRows(file, dir, kind string, profiles []archiveProfile) error {
	db, err := database.NewDB(file)
	if err != nil {
		return err
	}
	defer db.Close()
	if err = db.MigrateWithBackup(dir); err != nil {
		return err
	}
	rows, err := db.GetConn().Query("SELECT profile_id,user_data_dir,deleted_at FROM browser_profiles")
	if err != nil {
		return err
	}
	defer rows.Close()
	ids := map[string]archiveProfile{}
	for _, item := range profiles {
		ids[item.Value.ProfileId] = item
	}
	for rows.Next() {
		var id, path, deleted string
		if err = rows.Scan(&id, &path, &deleted); err != nil {
			return err
		}
		clean := filepath.ToSlash(path)
		if !localbackup.SafeName(clean) || strings.HasPrefix(clean, "../") {
			return errors.New("有实例使用外部数据目录，请按实例恢复")
		}
		if deleted != "" {
			continue
		}
		item, ok := ids[id]
		if !ok || filepath.Clean(path) != filepath.Clean(item.Value.UserDataDir) {
			return errors.New("实例索引与数据库不一致")
		}
		if kind == "full" && item.HasData && item.Folder != "data/"+clean {
			return errors.New("实例数据目录不属于本便携安装，请按实例恢复")
		}
		delete(ids, id)
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if len(ids) > 0 {
		return errors.New("快照中的实例数与清单不一致")
	}
	return nil
}

// Never replace an existing destination. A crash between two renames leaves
// enough information on disk to deterministically move the originals back.
func moveRestoreFile(from, to string) error {
	if _, err := os.Lstat(to); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("恢复目标已存在或不可用: %s", to)
	}
	if err := os.MkdirAll(filepath.Dir(to), 0700); err != nil {
		return err
	}
	return os.Rename(from, to)
}

func finishRestoreSwitch(root string) (string, error) {
	pending := filepath.Join(root, ".ant-restore")
	if _, err := os.Lstat(pending); errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	raw, err := os.ReadFile(filepath.Join(pending, "pending.json"))
	if err != nil {
		return "", err
	}
	var j restoreJournal
	if json.Unmarshal(raw, &j) != nil || (j.Kind != "light" && j.Kind != "full") {
		return "", errors.New("恢复计划不可用")
	}
	if id, err := uuid.Parse(j.ID); err != nil || id.String() != j.ID {
		return "", errors.New("恢复编号无效")
	}
	saved := filepath.Join(root, "backups", "before-restore-"+j.ID)
	ready := filepath.Join(pending, "ready")
	journal := filepath.Join(pending, "switching")
	all, incoming := j.paths()
	for _, p := range []string{pending, ready, filepath.Join(root, "backups"), saved, filepath.Join(root, "data"), filepath.Join(ready, "data"), filepath.Join(saved, "data")} {
		if st, e := os.Lstat(p); e == nil && (!st.IsDir() || st.Mode()&os.ModeSymlink != 0) {
			return "", errors.New("恢复目录不能使用链接")
		}
	}
	rollback := func(cause error) (string, error) {
		// When the incoming version is absent it has been moved into the live path.
		// Undo those moves first; repeated calls after a power loss are safe.
		if backupPathExists(journal) {
			for _, rel := range incoming {
				src, live := filepath.Join(ready, rel), filepath.Join(root, rel)
				if !backupPathExists(src) {
					if e := moveRestoreFile(live, src); e != nil {
						return "", e
					}
				}
			}
			for _, rel := range all {
				orig := filepath.Join(saved, rel)
				if backupPathExists(orig) {
					if e := moveRestoreFile(orig, filepath.Join(root, rel)); e != nil {
						return "", e
					}
				}
			}
		}
		if e := moveRestoreFile(pending, filepath.Join(saved, "cancelled")); e != nil {
			return "", e
		}
		return fmt.Sprintf("未应用恢复，已保留原数据。%v", cause), nil
	}
	if backupPathExists(journal) {
		return rollback(errors.New("上次恢复意外中断"))
	}
	if backupPathExists(saved) {
		if entries, e := os.ReadDir(saved); e != nil || len(entries) > 0 {
			return "", errors.New("恢复前备份目录已存在")
		}
	}
	for path, want := range map[string]string{"data/app.db": j.DB, "config.yaml": j.Config} {
		actual, e := backupSHA256File(filepath.Join(ready, path))
		if e != nil || actual != want {
			return rollback(errors.New("暂存的恢复文件已变化"))
		}
	}
	if err = validatePortableConfig(ready); err != nil {
		return rollback(err)
	}
	if err = os.WriteFile(journal, []byte(j.ID), 0600); err != nil {
		return "", err
	}
	if err = os.MkdirAll(saved, 0700); err != nil {
		return rollback(err)
	}
	for _, rel := range all {
		live := filepath.Join(root, rel)
		if _, err = os.Lstat(live); errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return rollback(err)
		}
		if err = moveRestoreFile(live, filepath.Join(saved, rel)); err != nil {
			return rollback(err)
		}
	}
	for _, rel := range incoming {
		if err = moveRestoreFile(filepath.Join(ready, rel), filepath.Join(root, rel)); err != nil {
			return rollback(err)
		}
	}
	if err = validatePortableConfig(root); err != nil {
		return rollback(err)
	}
	// Moving the journal out of the startup path is the commit point.
	if err = moveRestoreFile(pending, filepath.Join(saved, "completed")); err != nil {
		return rollback(err)
	}
	return "恢复成功。此前的原始文件完整保存在 " + saved, nil
}
