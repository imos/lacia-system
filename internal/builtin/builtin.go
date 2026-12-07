// Package builtin holds the definitions of the routines that come with
// lacia. Their text and procedure are of the version of the binary; the
// records choose which of them run and change them in routine.local.md
// (docs/design/schedules.md).
package builtin

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	builtinFiles "github.com/imos/lacia-system/docs/builtin"
	"github.com/imos/lacia-system/internal/orgpack"
	"github.com/imos/lacia-system/internal/update"
)

// Release is the version of a release build, which the command sets as it
// starts. A build from a clone has none.
var Release string

// IDs lists the routines this build offers, in order. The check for updates
// is left out of a build that is no release: it has no version to compare,
// and the owner is not asked to take in a routine that cannot work.
func IDs() []string {
	entries, _ := fs.ReadDir(builtinFiles.Defaults, "defaults/routines")
	var ids []string
	for _, entry := range entries {
		if id := strings.TrimSuffix(entry.Name(), ".md"); id != update.RoutineID || update.Comparable(Release) {
			ids = append(ids, id)
		}
	}
	return ids
}

// Text is the definition of a routine before the owner's name is filled in,
// or empty when none comes with lacia.
func Text(id string) string {
	data, err := fs.ReadFile(builtinFiles.Defaults, "defaults/routines/"+id+".md")
	if err != nil {
		return ""
	}
	return string(data)
}

// GitHubWatchID is the watch on GitHub. The owner takes it in by choice
// after connecting gh, so it is never offered as new to the records.
const GitHubWatchID = "S0006"

// IDsForRecords lists only built-in jobs applicable to the records. The pack
// check is enabled as part of registering a pack, not as a general new job;
// the watch on GitHub only once the records placed it.
func IDsForRecords(root string) []string {
	return slices.DeleteFunc(IDs(), func(id string) bool {
		switch id {
		case orgpack.RoutineID:
			return !exists(root, orgpack.StateFile)
		case GitHubWatchID:
			dir := filepath.Join("areas", "system", "routines", id)
			return !exists(root, filepath.Join(dir, "routine.local.md")) && !exists(root, filepath.Join(dir, "routine.md"))
		}
		return false
	})
}

func exists(root, name string) bool {
	_, err := os.Stat(filepath.Join(root, name))
	return err == nil
}
