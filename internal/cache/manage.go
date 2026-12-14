package cache

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Stats describes the current on-disk state of the wx cache directory.
type Stats struct {
	Directory      string     `json:"directory"`
	NoOp           bool       `json:"noop,omitempty"`
	Entries        int        `json:"entries"`
	ExpiredEntries int        `json:"expired_entries"`
	TotalBytes     int64      `json:"total_bytes"`
	OldestAt       *time.Time `json:"oldest_at,omitempty"`
	NewestAt       *time.Time `json:"newest_at,omitempty"`
}

// ClearResult reports how many entries and bytes were removed by Clear/ClearExpired.
type ClearResult struct {
	Directory  string `json:"directory"`
	Removed    int    `json:"removed"`
	FreedBytes int64  `json:"freed_bytes"`
}

// Stats inspects the cache directory and returns entry counts, expired count, and size.
func (c *Cache) Stats() (Stats, error) {
	if c == nil || c.noop {
		return Stats{NoOp: true}, nil
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return Stats{Directory: c.dir}, nil
		}
		return Stats{}, err
	}

	now := time.Now()
	st := Stats{Directory: c.dir}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		st.Entries++
		st.TotalBytes += info.Size()
		mt := info.ModTime().UTC()
		if st.OldestAt == nil || mt.Before(*st.OldestAt) {
			t := mt
			st.OldestAt = &t
		}
		if st.NewestAt == nil || mt.After(*st.NewestAt) {
			t := mt
			st.NewestAt = &t
		}
		if raw, readErr := os.ReadFile(filepath.Join(c.dir, entry.Name())); readErr == nil {
			var env struct {
				Expires time.Time `json:"expires"`
			}
			if json.Unmarshal(raw, &env) == nil && !env.Expires.IsZero() && now.After(env.Expires) {
				st.ExpiredEntries++
			}
		}
	}
	return st, nil
}

// ClearWithReport removes cached JSON entries from the cache directory and
// returns entry count and freed byte totals.
// If expiredOnly is true, only expired (or corrupt) entries are removed.
func (c *Cache) ClearWithReport(expiredOnly bool) (ClearResult, error) {
	if c == nil || c.noop {
		return ClearResult{}, nil
	}
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		if os.IsNotExist(err) {
			return ClearResult{Directory: c.dir}, nil
		}
		return ClearResult{}, err
	}

	now := time.Now()
	res := ClearResult{Directory: c.dir}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		fullPath := filepath.Join(c.dir, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}
		if expiredOnly {
			raw, readErr := os.ReadFile(fullPath)
			if readErr != nil {
				continue
			}
			var env struct {
				Expires time.Time `json:"expires"`
			}
			if json.Unmarshal(raw, &env) == nil && !env.Expires.IsZero() && !now.After(env.Expires) {
				continue
			}
		}
		if err := os.Remove(fullPath); err == nil {
			res.Removed++
			res.FreedBytes += info.Size()
		}
	}
	return res, nil
}
