package promote

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/manifest"
	"github.com/SaumoPal97/flagferry/internal/model"
)

// DefaultBackupDir is ~/.flagferry/backups.
func DefaultBackupDir() string {
	if home, err := os.UserHomeDir(); err == nil {
		return filepath.Join(home, ".flagferry", "backups")
	}
	return ".flagferry-backups"
}

// SaveBackup writes the current target state of every flag the plans will
// change as a manifest that `flagferry import` can restore. It returns the
// file path, or "" when nothing will change.
func SaveBackup(project string, target flagsmith.Environment, plans []*Plan, dir string, now time.Time) (string, error) {
	var flags []*model.Flag
	for _, p := range plans {
		if p.Err == nil && !p.NoOp() && p.Current != nil {
			flags = append(flags, p.Current)
		}
	}
	if len(flags) == 0 {
		return "", nil
	}
	data, err := manifest.Marshal(manifest.FromFlags(project, target.Name, flags, now))
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	name := fmt.Sprintf("%s-%s-%s.yaml", now.Format("20060102-150405"), Slug(project), Slug(target.Name))
	path := filepath.Join(dir, name)
	return path, os.WriteFile(path, data, 0o644)
}

// Slug makes a name safe for file names.
func Slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	return strings.Trim(b.String(), "-")
}
