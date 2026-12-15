package backend

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// All mutations are staged. The live profiles are only changed after the
// SQLite transaction commits, even when a batch fails partway through.
func (a *App) updateProfileTags(ids []string, all bool, transform func([]string) []string) error {
	m := a.browserMgr
	m.Mutex.Lock()
	defer m.Mutex.Unlock()
	selected := make(map[string]bool, len(ids))
	for _, id := range ids {
		selected[id] = true
	}
	var changed []*BrowserProfile
	now := time.Now().Format(time.RFC3339)
	for id, p := range m.Profiles {
		if !all && !selected[id] {
			continue
		}
		candidate := *p
		candidate.Tags = transform(slices.Clone(p.Tags))
		if slices.Equal(candidate.Tags, p.Tags) {
			continue
		}
		candidate.UpdatedAt = now
		changed = append(changed, &candidate)
	}
	if err := m.PersistChanges(changed); err != nil {
		return err
	}
	for _, p := range changed {
		*m.Profiles[p.ProfileId] = *p
	}
	return nil
}

func uniqueProfileTags(tags []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, tag := range tags {
		if !seen[tag] {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	return out
}

func (a *App) BrowserProfileBatchSetTags(profileIds []string, tags []string, replace bool) error {
	return a.updateProfileTags(profileIds, false, func(old []string) []string {
		if replace {
			return uniqueProfileTags(tags)
		}
		return uniqueProfileTags(append(old, tags...))
	})
}

func (a *App) BrowserProfileBatchRemoveTags(profileIds []string, tags []string) error {
	remove := map[string]bool{}
	for _, tag := range tags {
		remove[tag] = true
	}
	return a.updateProfileTags(profileIds, false, func(old []string) []string {
		return slices.DeleteFunc(old, func(tag string) bool { return remove[tag] })
	})
}

func (a *App) BrowserRenameTag(oldName string, newName string) error {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || newName == "" {
		return fmt.Errorf("标签名称不能为空")
	}
	return a.updateProfileTags(nil, true, func(tags []string) []string {
		changed := false
		for i, t := range tags {
			if strings.EqualFold(t, oldName) {
				tags[i] = newName
				changed = true
			}
		}
		if !changed {
			return tags
		}
		return uniqueProfileTags(tags)
	})
}
