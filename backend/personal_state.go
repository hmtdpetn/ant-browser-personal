package backend

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"strings"
	"sync"
	"time"
)

// Only the controller owns these workers. No OS services or system scheduled tasks.
type personalState struct {
	gate              launchGate
	routes            sync.Mutex
	managed           map[string]string
	mu                sync.Mutex
	ctx               context.Context
	cancel            context.CancelFunc
	wg                sync.WaitGroup
	stopped           bool
	backupActive      string
	externalBackup    string
	resumeAfterCancel func()
	updateCancel      context.CancelFunc
}

func (a *App) startPersonal() {
	ctx, cancel := context.WithCancel(a.ctx)
	a.personal.mu.Lock()
	a.personal.ctx, a.personal.cancel = ctx, cancel
	a.personal.mu.Unlock()
	var limits RuntimeLimits
	if err := a.readOption("launch", &limits); err == nil {
		a.personal.gate.configure(limits)
	}
	a.reconcileProfileRuntimeFromGateway()
	a.personalWorker(a.runBackupSchedule)
	a.personalWorker(a.runProxyFailover)
	a.personalWorker(a.checkOnStart)
}
func (a *App) personalWorker(task func(context.Context)) {
	s := &a.personal
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped || s.ctx == nil {
		return
	}
	s.wg.Add(1)
	go func() { defer s.wg.Done(); task(s.ctx) }()
}
func (a *App) stopPersonal() {
	s := &a.personal
	s.mu.Lock()
	s.stopped = true
	if s.updateCancel != nil {
		s.updateCancel()
	}
	if s.cancel != nil {
		s.cancel()
	}
	s.mu.Unlock()
	s.gate.close()
	s.wg.Wait()
}
func (a *App) readOption(key string, out any) error {
	if a.db == nil {
		return fmt.Errorf("本地存储尚未就绪")
	}
	var raw string
	err := a.db.GetConn().QueryRow("SELECT value FROM personal_settings WHERE key=?", key).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(raw), out)
}
func (a *App) writeOption(key string, value any) error {
	if a.db == nil {
		return fmt.Errorf("本地存储尚未就绪")
	}
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = a.db.GetConn().Exec("INSERT INTO personal_settings(key,value) VALUES(?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value", key, string(b))
	return err
}

type InboxItem struct {
	ID          int64  `json:"id"`
	Category    string `json:"category"`
	Level       string `json:"level"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Destination string `json:"destination"`
	CreatedAt   string `json:"createdAt"`
	Seen        bool   `json:"seen"`
}

func (a *App) notify(category, level, title, detail, destination string) {
	if a == nil || a.db == nil {
		return
	}
	// Callers supply a short summary, never raw transport errors, credentials or config.
	detail = strings.TrimSpace(detail)
	if r := []rune(detail); len(r) > 250 {
		detail = string(r[:250]) + "…"
	}
	conn := a.db.GetConn()
	_, err := conn.Exec("INSERT INTO personal_notifications(category,level,title,detail,destination,created_at) VALUES(?,?,?,?,?,?)", category, level, title, detail, destination, time.Now().Format(time.RFC3339))
	if err != nil {
		return
	}
	_, _ = conn.Exec("DELETE FROM personal_notifications WHERE id <= (SELECT id FROM personal_notifications ORDER BY id DESC LIMIT 1 OFFSET 200)")
	a.notifyInbox()
}
func (a *App) notifyInbox() {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "personal:inbox")
	}
}
func (a *App) InboxList() ([]InboxItem, error) {
	items := []InboxItem{}
	if a.db == nil {
		return items, nil
	}
	rows, err := a.db.GetConn().Query("SELECT id,category,level,title,detail,destination,created_at,seen FROM personal_notifications ORDER BY id DESC LIMIT 200")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var n InboxItem
		if err = rows.Scan(&n.ID, &n.Category, &n.Level, &n.Title, &n.Detail, &n.Destination, &n.CreatedAt, &n.Seen); err != nil {
			return nil, err
		}
		items = append(items, n)
	}
	return items, rows.Err()
}
func (a *App) InboxMarkRead(id int64) error {
	if id < 0 || a.db == nil {
		return errors.New("无效的通知编号")
	}
	_, err := a.db.GetConn().Exec("UPDATE personal_notifications SET seen=1 WHERE id=? OR ?=0", id, id)
	if err == nil {
		a.notifyInbox()
	}
	return err
}
func (a *App) InboxClear() error {
	if a.db == nil {
		return errors.New("通知尚未就绪")
	}
	_, err := a.db.GetConn().Exec("DELETE FROM personal_notifications")
	if err == nil {
		a.notifyInbox()
	}
	return err
}
