package backend

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"ant-chrome/backend/internal/localbackup"
)

func (g *launchGate) pauseForBackup(kind string, ids []string) (func(), error) {
	if kind != "profiles" {
		return g.pauseWhenIdle("本地备份或恢复进行中，请稍后启动")
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.pause != "" || len(g.starting) > 0 || len(g.queue) > 0 {
		return nil, errNeedsIdle
	}
	for _, id := range ids {
		if g.running[id] {
			return nil, errNeedsIdle
		}
	}
	g.pause = "正在备份指定实例，请稍后启动"
	return func() { g.mu.Lock(); defer g.mu.Unlock(); g.pause = ""; g.signal() }, nil
}

func calendarTime(now time.Time, clock string) time.Time {
	t, err := time.ParseInLocation("15:04", clock, now.Location())
	if err != nil {
		return time.Time{}
	}
	return time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
}
func dueLocalBackup(p BackupPlan, lastLight, lastFull string, now time.Time) (light, full bool) {
	since, _ := time.Parse(time.RFC3339Nano, lastLight)
	t := calendarTime(now, p.DailyTime)
	enabled, _ := time.Parse(time.RFC3339Nano, p.DailySince)
	if !t.IsZero() && now.Before(t) {
		t = t.AddDate(0, 0, -1)
	}
	light = p.Daily && !t.IsZero() && !t.Before(enabled) && (since.Before(enabled) || since.Before(t.AddDate(0, 0, 1-max(1, p.EveryDays))))
	prev, _ := time.Parse(time.RFC3339Nano, lastFull)
	w := calendarTime(now, p.WeeklyTime)
	if w.IsZero() || !p.Weekly {
		return light, false
	}
	day := (int(w.Weekday()) - p.Weekday + 7) % 7
	w = w.AddDate(0, 0, -day)
	if now.Before(w) {
		w = w.AddDate(0, 0, -7)
	}
	// A new schedule starts at the next specified day. A previous missed run
	// is made up when the controller next runs, while all instances are idle.
	weeklySince, _ := time.Parse(time.RFC3339Nano, p.WeeklySince)
	full = !w.Before(weeklySince) && prev.Before(w)
	return
}

func (a *App) runBackupSchedule(ctx context.Context) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	warned := false
	nextAttempt := time.Time{}
	for {
		if ctx.Err() != nil {
			return
		}
		now := time.Now()
		plan, err := a.localPlan()
		if err == nil && now.After(nextAttempt) && (plan.Daily || plan.Weekly) {
			var light, full string
			_ = a.readOption("backup.last.light", &light)
			_ = a.readOption("backup.last.full", &full)
			daily, weekly := dueLocalBackup(plan, light, full, now)
			if daily {
				_, err = a.makeBackup(ctx, "light", nil, true)
			}
			if err == nil && weekly {
				kind := "full"
				if len(plan.ProfileIDs) > 0 {
					kind = "profiles"
				}
				_, err = a.makeBackup(ctx, kind, plan.ProfileIDs, true)
			}
			if errors.Is(err, errNeedsIdle) {
				if !warned {
					a.notify("backup", "warning", "定时备份已延后", "实例仍在使用，空闲后会自动重试。", backupDest)
					warned = true
				}
			} else if err != nil && !errors.Is(err, errMaintenance) {
				nextAttempt = now.Add(30 * time.Minute)
			} else if err == nil {
				warned = false
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// Manual archives never participate. Even a renamed or modified file needs a
// matching local receipt and checksum before it can be removed. Preserve at
// least the newest archive in each category, even if this exceeds the budget.
func (a *App) pruneLocalBackups(p BackupPlan, newest string) {
	history, err := a.backupHistory(p)
	if err != nil {
		return
	}
	var total int64
	count := map[string]int{}
	type archive struct {
		record  localbackup.Record
		receipt backupReceipt
		expired bool
	}
	var older []archive
	for _, r := range history {
		if !r.Automatic || r.Kind == "invalid" {
			continue
		}
		var proof backupReceipt
		path, e := archivePath(p.Directory, r.ID)
		if e != nil || a.readOption("backup.receipt."+r.ID, &proof) != nil || !proof.Record.Automatic || proof.Record.ID != r.ID || proof.Record.Kind != r.Kind || proof.Location != path || proof.SHA256 == "" {
			continue
		}
		count[r.Kind]++
		total += r.Size
		keep := p.KeepFull
		if r.Kind == "light" {
			keep = p.KeepLight
		}
		if count[r.Kind] > 1 && r.ID != newest {
			older = append(older, archive{r, proof, count[r.Kind] > keep})
		}
	}
	budget := int64(p.MaxGB) << 30
	for i := len(older) - 1; i >= 0; i-- {
		item := older[i]
		if total <= budget && !item.expired {
			continue
		}
		file := item.receipt.Location
		if !backupSamePath(filepath.Dir(file), p.Directory) || !strings.HasPrefix(filepath.Base(file), "ant-") {
			continue
		}
		st, e := os.Lstat(file)
		if e != nil || !st.Mode().IsRegular() || st.Size() != item.record.Size || st.ModTime().UnixNano() != item.receipt.Modified {
			continue
		}
		hash, e := backupSHA256File(file)
		if e != nil || hash != item.receipt.SHA256 {
			continue
		}
		if os.Remove(file) == nil {
			total -= item.record.Size
			_, _ = a.db.GetConn().Exec("DELETE FROM personal_settings WHERE key=?", "backup.receipt."+item.record.ID)
		}
	}
	if total > budget {
		a.notify("backup", "warning", "自动备份超出空间预算", "已保留各类型的最新副本。请检查目录空间或调整计划。", backupDest)
	}
}
