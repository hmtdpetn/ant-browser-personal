package database

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const versionTable = `CREATE TABLE IF NOT EXISTS schema_migrations(
 version INTEGER PRIMARY KEY, desc TEXT NOT NULL DEFAULT '',
 applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP)`

// Snapshot writes a consistent database image, including committed WAL pages.
// It never overwrites a user's existing backup.
func (db *DB) Snapshot(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("备份目标已存在或不可用")
	}
	work, err := os.MkdirTemp(filepath.Dir(path), ".snapshot-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	tmp := filepath.Join(work, "app.db")
	if _, err = db.conn.Exec("VACUUM INTO ?", tmp); err != nil {
		return fmt.Errorf("生成数据库快照失败: %w", err)
	}
	if err = VerifyImage(tmp); err != nil {
		return err
	}
	if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("备份路径冲突")
	}
	return os.Rename(tmp, path)
}

func VerifyImage(path string) error {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return errors.New("缺少有效的数据库文件")
	}
	c, err := sql.Open("sqlite", path)
	if err != nil {
		return err
	}
	defer c.Close()
	var result string
	if err = c.QueryRow("PRAGMA integrity_check").Scan(&result); err != nil {
		return err
	}
	if result != "ok" {
		return errors.New("备份数据库完整性校验失败")
	}
	return nil
}

func columns(c *sql.DB, table string) (map[string]bool, error) {
	// All identifiers are derived solely from the embedded migrations.
	rows, err := c.Query("SELECT name FROM pragma_table_info(?)", table)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		keys[name] = true
	}
	return keys, rows.Err()
}

// Check the actual schema even when the version counter looks current. Repair
// additive fields only. In particular, never re-run the v14 data conversion.
func (db *DB) repairPlan(version int) ([]string, error) {
	var plan []string
	if version == 0 {
		return nil, nil
	}
	seen := map[string]map[string]bool{}
	for _, m := range migrations {
		if m.version > version {
			break
		}
		for _, stmt := range m.stmts {
			s := strings.TrimSpace(stmt)
			fields := strings.Fields(s)
			if len(fields) < 6 {
				continue
			}
			switch {
			case strings.HasPrefix(s, "CREATE TABLE IF NOT EXISTS "):
				table := strings.Split(fields[5], "(")[0]
				cols, err := columns(db.conn, table)
				if err != nil {
					return nil, err
				}
				if len(cols) == 0 {
					if table == "browser_profiles" || table == "browser_proxies" {
						return nil, fmt.Errorf("主表 %s 缺失，已停止升级", table)
					}
					plan = append(plan, s)
				}
				seen[table] = cols
			case strings.HasPrefix(s, "ALTER TABLE ") && fields[3] == "ADD" && fields[4] == "COLUMN":
				table, col := fields[2], fields[5]
				if !seen[table][col] {
					plan = append(plan, s)
				}
			}
		}
	}
	if len(plan) > 0 {
		for _, m := range migrations {
			if m.version > version {
				break
			}
			for _, stmt := range m.stmts {
				if strings.HasPrefix(stmt, "CREATE INDEX IF NOT EXISTS ") || strings.HasPrefix(stmt, "CREATE UNIQUE INDEX IF NOT EXISTS ") {
					plan = append(plan, stmt)
				}
			}
		}
	}
	return plan, nil
}

func (db *DB) MigrateWithBackup(dir string) error {
	var current, tables, hasVersion int
	if err := db.conn.QueryRow(`SELECT COUNT(*),coalesce(sum(name='schema_migrations'),0) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%'`).Scan(&tables, &hasVersion); err != nil {
		return err
	}
	if hasVersion > 0 {
		if err := db.conn.QueryRow("SELECT COALESCE(MAX(version),0) FROM schema_migrations").Scan(&current); err != nil {
			return err
		}
	}
	latest := migrations[len(migrations)-1].version
	if current > latest {
		return fmt.Errorf("数据库版本 %d 高于本程序支持的 %d，请使用匹配版本", current, latest)
	}
	if tables > hasVersion && current == 0 {
		var count int
		if err := db.conn.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name='browser_profiles' AND type='table'").Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return errors.New("数据库格式不匹配，未写入任何记录")
		}
	}
	if current >= 13 {
		var desc string
		err := db.conn.QueryRow("SELECT desc FROM schema_migrations WHERE version=13").Scan(&desc)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if strings.Contains(desc, "历史标签") {
			return errors.New("检测到其他分支的数据库，请在独立目录中导入备份，不能原地覆盖")
		}
	}
	var health string
	if err := db.conn.QueryRow("PRAGMA quick_check").Scan(&health); err != nil {
		return err
	}
	if health != "ok" {
		return errors.New("原库快速校验未通过，请先检查备份")
	}
	repair, err := db.repairPlan(current)
	if err != nil {
		return err
	}
	if current == latest && len(repair) == 0 {
		return nil
	}
	if tables > hasVersion && db.path != "" && db.path != ":memory:" {
		if dir == "" {
			dir = filepath.Join(filepath.Dir(db.path), "db-backups")
		}
		dest := filepath.Join(dir, "pre-migrate-"+time.Now().Format("20060102-150405.000000000")+".db")
		if err := db.Snapshot(dest); err != nil {
			return fmt.Errorf("无法保存迁移前备份，原数据库保持不变: %w", err)
		}
	}
	tx, err := db.conn.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(versionTable); err != nil {
		return err
	}
	for _, stmt := range repair {
		if _, err = tx.Exec(stmt); err != nil {
			return fmt.Errorf("补齐缺失字段失败: %w", err)
		}
	}
	for _, m := range migrations {
		if m.version > current {
			if err = migrateIn(tx, m); err != nil {
				return fmt.Errorf("迁移 v%d 失败，已回滚: %w", m.version, err)
			}
		}
	}
	if err = tx.QueryRow("PRAGMA quick_check").Scan(&health); err != nil {
		return err
	}
	if health != "ok" {
		return errors.New("升级后校验失败，已回滚")
	}
	return tx.Commit()
}
