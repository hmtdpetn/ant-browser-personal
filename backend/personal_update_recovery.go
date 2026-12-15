package backend

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"ant-chrome/backend/internal/database"
)

func sealUpdateState(root, folder string) error {
	if err := validatePortableConfig(root); err != nil {
		return err
	}
	target := filepath.Join(folder, "at-exit")
	if err := os.Mkdir(target, 0700); err != nil {
		return err
	}
	if err := backupCopyFile(filepath.Join(root, "config.yaml"), filepath.Join(target, "config.yaml")); err != nil {
		return err
	}
	db, err := database.NewDB(filepath.Join(root, "data", "app.db"))
	if err != nil {
		return err
	}
	defer db.Close()
	if err = db.Snapshot(filepath.Join(target, "data", "app.db")); err != nil {
		return err
	}
	return validatePortableConfig(target)
}

// The old executable and database must agree on the schema. Retain the failed
// upgrade image as well, and reuse the crash-safe light restore journal.
func restoreSealedState(root, folder string) error {
	source := filepath.Join(folder, "at-exit")
	if err := validatePortableConfig(source); err != nil {
		return err
	}
	if backupPathExists(filepath.Join(root, ".ant-restore")) {
		return errors.New("已存在待恢复任务")
	}
	stage, err := os.MkdirTemp(root, ".update-rollback-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	ready := filepath.Join(stage, "ready")
	if err = os.MkdirAll(filepath.Join(ready, "data"), 0700); err != nil {
		return err
	}
	for _, file := range []string{"config.yaml", "data/app.db"} {
		if err = backupCopyFile(filepath.Join(source, file), filepath.Join(ready, file)); err != nil {
			return err
		}
	}
	if err = queueRestoreSwitch(stage, root, "light"); err != nil {
		return err
	}
	message, err := finishRestoreSwitch(root)
	if err != nil {
		return err
	}
	if !strings.HasPrefix(message, "恢复成功") {
		return errors.New("更新前状态仍在 backups/updates，需手动确认")
	}
	return nil
}
