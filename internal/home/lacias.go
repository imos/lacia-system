package home

import (
	"bufio"
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Profiles reads the file of the machine's settings as plainly as the
// launcher must: the lines of the common part under "", and those of each
// [profile] under its name. A file that cannot be read has none. The
// binary checks the file more strictly where it reads it for the server.
func Profiles(path string) map[string]map[string]string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	values := map[string]map[string]string{"": {}}
	section := ""
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			values[section] = map[string]string{}
			continue
		}
		if key, value, ok := strings.Cut(line, "="); ok && !strings.HasPrefix(line, "#") {
			values[section][strings.TrimSpace(key)] = strings.TrimSpace(value)
		}
	}
	return values
}

// Lacia is a lacia the file of the machine names: a profile (Name), or the
// common part (Name ""), with the root it uses. A mirror is a copy kept to
// be read only (docs/design/settings.md).
type Lacia struct {
	Name, Root string
	Mirror     bool
	// Label is what the owner is told the lacia is: the label of its
	// profile, or else its name.
	Label string
	// Every is the mirror-every of the profile, as written.
	Every string
}

// Lacias are the lacias the file at path names: the root of the common
// part, then each profile that has a root, its own or the common one, in
// the order of their names. "~/" in a root is the home of the user.
func Lacias(getenv func(string) string, path string) []Lacia {
	profiles := Profiles(path)
	common := profiles[""]
	var list []Lacia
	if common["root"] != "" {
		list = append(list, Lacia{Root: expand(getenv, common["root"]), Label: common["label"]})
	}
	for _, name := range slices.Sorted(maps.Keys(profiles)) {
		p := profiles[name]
		root := cmp.Or(p["root"], common["root"])
		if name == "" || root == "" {
			continue
		}
		mirror, _ := strconv.ParseBool(p["mirror"])
		list = append(list, Lacia{Name: name, Root: expand(getenv, root), Mirror: mirror,
			Label: cmp.Or(p["label"], name), Every: cmp.Or(p["mirror-every"], common["mirror-every"])})
	}
	return list
}

func expand(getenv func(string) string, path string) string {
	if rest, ok := strings.CutPrefix(path, "~/"); ok {
		return filepath.Join(User(getenv), rest)
	}
	return path
}

// MachineSettings is the file of the machine's settings that the commands
// read: the one LACIA_CONFIG names, as a server tells the conversations it
// starts, or else the first place that has it (Settings).
func MachineSettings(getenv func(string) string) string {
	if env := getenv("LACIA_CONFIG"); env != "" && exists(env) {
		return env
	}
	return Settings(getenv).Path()
}

// The commands that only read, which may run in a mirror: the binary's
// own and its machine's, and the reading forms of lacia task.
var mirrorReads = map[string][]string{
	"help": nil, "-h": nil, "--help": nil, "--version": nil, "version": nil,
	"rules": nil, "words": nil, "docs": nil, "root": nil, "open": nil, "shell": nil,
	"config": nil, "doctor": nil, "here": nil, "who": nil, "busy": nil,
	"update": nil, "setup": nil, "tools": nil, "uninstall": nil, "shims": nil, "agent": nil, "layout": nil,
	"task": {"list", "show", "log", "path", "lint"},
}

// MirrorRefusal is the reason not to run the command of args where dir is,
// or nil to run it. In a lacia the file of the machine keeps as a mirror,
// lacia starts no conversation, and runs no command that writes the
// records, so that nothing is written to a copy that its own server
// overwrites. A command given another lacia (LACIA_TASKS, as in a
// conversation, or --root, --profile, --config) writes to that one and
// runs. The launcher and the binary both ask, so that a binary of an
// older version, put back, still refuses.
func MirrorRefusal(getenv func(string) string, dir string, args []string) error {
	if len(args) == 0 {
		return nil
	}
	if subs, ok := mirrorReads[args[0]]; ok && (subs == nil || len(args) > 1 && slices.Contains(subs, args[1])) {
		return nil
	}
	starts := args[0] == "codex" || args[0] == "claude"
	if !starts && (getenv("LACIA_TASKS") != "" || slices.ContainsFunc(args, otherLacia)) {
		return nil
	}
	root, ok := Enclosing(dir)
	if !ok {
		return nil
	}
	settings := MachineSettings(getenv)
	var mirror *Lacia
	usual := ""
	lacias := Lacias(getenv, settings)
	for i, l := range lacias {
		if l.Mirror && SamePlace(l.Root, root) {
			mirror = &lacias[i]
		}
	}
	if mirror == nil {
		return nil
	}
	profile := getenv("LACIA_PROFILE")
	if values := Profiles(settings); values[profile] == nil || profile == "" {
		profile = values[""]["default"]
	}
	for _, l := range lacias {
		if !l.Mirror && (l.Name == profile || usual == "") && !SamePlace(l.Root, root) {
			usual = l.Root
		}
	}
	what := "記録を書くコマンド"
	if starts {
		what = "会話を起動するコマンド"
	}
	text := fmt.Sprintf("ここ（%s）は、読むためだけのレイシア（%s）の中です。lacia %sは%sなので、ここでは使えません。", root, mirror.Label, args[0], what)
	if usual != "" {
		text += fmt.Sprintf("ふだんのレイシア（%s）に移って、もう1度実行してください。", usual)
	} else {
		text += "ふだん使うレイシアのディレクトリーに移って、もう1度実行してください。"
	}
	return fmt.Errorf("%sこのレイシアを読むだけなら、lacia task showやlacia task listは、ここでも使えます", text)
}

func otherLacia(arg string) bool {
	for _, name := range []string{"--root", "--profile", "--config"} {
		if arg == name || strings.HasPrefix(arg, name+"=") {
			return true
		}
	}
	return false
}

// SamePlace reports whether two paths are one directory, through links.
func SamePlace(a, b string) bool {
	if filepath.Clean(a) == filepath.Clean(b) {
		return true
	}
	x, err := os.Stat(a)
	if err != nil {
		return false
	}
	y, err := os.Stat(b)
	return err == nil && os.SameFile(x, y)
}
