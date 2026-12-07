package versions

import (
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/platform"
)

// SetAside moves the launcher named file in d out of the way of a new one:
// Windows cannot replace a running program, but can rename it.
func SetAside(d *disk.Dir, file string) error {
	if _, err := d.Lstat(file); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	aside := asideName + platform.ExeSuffix
	d.Remove(aside)
	if _, err := d.Lstat(aside); err == nil {
		// The one set aside before is still running.
		aside = asideName + "-" + strconv.FormatInt(time.Now().UnixNano(), 36) + platform.ExeSuffix
	}
	return d.Rename(file, aside)
}
