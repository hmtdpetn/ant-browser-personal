package browser

import (
	"errors"
	"time"
)

// A restore never overwrites an existing directory. A replaced row keeps its
// original ID and path in trash, and the restored copy receives a fresh ID.
type RestoreProfile struct {
	Profile    *Profile
	PreviousID string
	Extensions []string
	Configured bool
	SourceID   string
}

func (d *SQLiteProfileDAO) ImportCopies(batch []RestoreProfile) error {
	tx, err := d.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().Format(time.RFC3339)
	for _, entry := range batch {
		if entry.PreviousID != "" {
			r, e := tx.Exec("UPDATE browser_profiles SET deleted_at=?,updated_at=? WHERE profile_id=? AND deleted_at=''", now, now, entry.PreviousID)
			if e != nil {
				return e
			}
			if n, e := r.RowsAffected(); e != nil || n != 1 {
				return errors.New("恢复目标已变化")
			}
		}
		p := entry.Profile
		if err = upsertProfile(tx, p); err != nil {
			return err
		}
		if err = syncScopedMembership(tx, p.ProfileId, entry.Extensions); err != nil {
			return err
		}
		if entry.Configured {
			if _, err = tx.Exec("INSERT INTO browser_profile_extension_settings(profile_id,configured,updated_at) VALUES(?,1,?)", p.ProfileId, now); err != nil {
				return err
			}
			for _, id := range entry.Extensions {
				if _, err = tx.Exec("INSERT OR IGNORE INTO browser_profile_extensions(profile_id,extension_id,enabled,created_at) SELECT ?,extension_id,1,? FROM browser_extensions WHERE extension_id=?", p.ProfileId, now, id); err != nil {
					return err
				}
			}
		}
	}
	return tx.Commit()
}
