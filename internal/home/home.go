// Package home says where the tool keeps its own files on a machine: the
// binary, the settings of the machine, the state and the logs of the server,
// and the source of a clone (docs/design/settings.md).
//
// A machine set up by this version keeps its settings and secrets in
// ~/.config/lacia, the state and the logs of a server in local/runtime of
// its lacia, and the binary under ~/.local/state/lacia. A machine set up
// before kept them all in ~/.lacia; lacia layout migrate moves them. A file
// is read from the new place first, then from ~/.lacia, so that a machine
// keeps working while it is moved.
package home

import (
	"os"
	"path/filepath"
)

// User accepts HOME where it is explicitly set, including for separate
// logins. Windows normally supplies USERPROFILE instead.
func User(getenv func(string) string) string {
	if dir := getenv("HOME"); dir != "" {
		return dir
	}
	return getenv(profileVariable)
}

// Dir is the directory of the tool: LACIA_HOME, or ~/.lacia on a machine
// set up before (Legacy), or else the directory of the versions, as on a
// Pod, whose LACIA_HOME is that directory.
func Dir(getenv func(string) string) string {
	if dir := getenv("LACIA_HOME"); dir != "" {
		return dir
	}
	if legacy := Legacy(getenv); exists(legacy) {
		return legacy
	}
	return Versions(getenv)
}

// Legacy is ~/.lacia, where a machine set up before this version keeps
// its files. lacia layout migrate leaves links there, and the owner
// removes it later.
func Legacy(getenv func(string) string) string { return filepath.Join(User(getenv), ".lacia") }

// fresh reports whether the settings of a new file go to the new place:
// on a machine without ~/.lacia and without LACIA_HOME.
func fresh(getenv func(string) string) bool {
	return getenv("LACIA_HOME") == "" && !exists(Legacy(getenv))
}

// Config holds the settings of the machine. bin/ and src/ lie beside it,
// and so do state/ and logs/ of a server whose lacia has no local/runtime
// (Runtime).
func Config(getenv func(string) string) string { return filepath.Join(Dir(getenv), "config") }

// Runtime is the directory of a lacia's own running files: the state and
// the logs of its server, under local/runtime of the lacia at root. While a
// lacia has no such directory, as before it is moved (lacia layout migrate),
// they stay in the directory of the tool (Dir), so a machine keeps working
// with this version as it is. Only an existing directory is taken: nothing
// makes local/runtime but the move.
func Runtime(getenv func(string) string, root string) string {
	if root != "" {
		dir := filepath.Join(root, "local", "runtime")
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			return dir
		}
	}
	return Dir(getenv)
}

// Enclosing is the lacia that dir lies in: the nearest of dir and its
// parents that holds .lacia/config.json. The launcher finds the lacia of
// where it runs by it, as the binary does.
func Enclosing(dir string) (string, bool) {
	for {
		if info, err := os.Stat(filepath.Join(dir, ".lacia", "config.json")); err == nil && info.Mode().IsRegular() {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// UserConfig is ~/.config/lacia (under XDG_CONFIG_HOME where it is set): the
// place the settings of the machine are moving to, and the place of the
// secrets.
func UserConfig(getenv func(string) string) string {
	base := getenv("XDG_CONFIG_HOME")
	if base == "" {
		base = filepath.Join(User(getenv), ".config")
	}
	return filepath.Join(base, "lacia")
}

// Versions is ~/.local/state/lacia (under XDG_STATE_HOME where it is set):
// the versions of the binary, and the names of the one in use and the one
// before it, which the launcher at ~/.local/bin/lacia reads
// (docs/design/install.md).
func Versions(getenv func(string) string) string {
	base := getenv("XDG_STATE_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(User(getenv), ".local", "state")
	}
	return filepath.Join(base, "lacia")
}

// File is a settings file of the machine in the places it is looked for.
// User is the new place, and Tools the place under ~/.lacia. New says that
// a file that is nowhere yet is written in the new place.
type File struct {
	User, Tools string
	New         bool
}

// Settings is the file of the settings of lacia serve that stay with the
// machine, such as where the records are and which commands start the
// conversations.
func Settings(getenv func(string) string) File {
	return File{User: filepath.Join(UserConfig(getenv), "lacia.conf"), Tools: filepath.Join(Config(getenv), "lacia.conf"), New: fresh(getenv)}
}

// Logins is the list of the logins of the machine (docs/design/logins.md).
// LACIA_CONFIG_DIR, where it is set, names the one directory to read.
func Logins(getenv func(string) string) File {
	if dir := getenv("LACIA_CONFIG_DIR"); dir != "" {
		path := filepath.Join(dir, "logins.json")
		return File{User: path, Tools: path}
	}
	return File{User: filepath.Join(UserConfig(getenv), "logins.json"), Tools: filepath.Join(Config(getenv), "logins.json"), New: fresh(getenv)}
}

// Path is the file to read and to write: the first of the places that
// has it, or the place a new file goes when none has.
func (f File) Path() string {
	for _, path := range []string{f.User, f.Tools} {
		if exists(path) {
			return path
		}
	}
	if f.New {
		return f.User
	}
	return f.Tools
}

// Place names the place of path among those of the file, for the owner.
func (f File) Place(path string) string {
	switch path {
	case f.User:
		return "新しい場所"
	case f.Tools:
		return "これまでの場所"
	}
	return "指定された場所"
}

// Secret is the file of a secret the owner placed for a profile: in
// ~/.config/lacia/secrets/<profile>/ first, then in ~/.config/lacia/secrets/.
// It is "" when neither has the file.
func Secret(getenv func(string) string, profile, name string) string {
	dir := filepath.Join(UserConfig(getenv), "secrets")
	places := []string{filepath.Join(dir, name)}
	if profile != "" {
		places = []string{filepath.Join(dir, profile, name), places[0]}
	}
	for _, path := range places {
		if exists(path) {
			return path
		}
	}
	return ""
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
