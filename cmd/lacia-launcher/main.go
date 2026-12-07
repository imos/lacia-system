// Command lacia-launcher is what ~/.local/bin/lacia is: a small program that
// picks the version of lacia to run from ~/.local/state/lacia and starts it.
// It reads no network and no records, so that it seldom needs to change,
// and it tells what to do when no version starts, without the binary
// (docs/design/install.md).
package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/effect/program"
	"github.com/imos/lacia-system/internal/home"
	"github.com/imos/lacia-system/internal/platform"
	"github.com/imos/lacia-system/internal/versions"
)

// launcherVersion is the form of the launcher. lacia setup replaces an
// installed launcher only by one of a higher form, so raise it when the
// launcher changes in a way that matters.
const launcherVersion = 3

func main() {
	args := os.Args[1:]
	if len(args) == 1 && args[0] == "--launcher-version" {
		fmt.Println(launcherVersion)
		return
	}
	if len(args) == 1 && args[0] == "--launcher-status" {
		status(os.Stdout, os.Getenv)
		return
	}
	if wd, err := os.Getwd(); err == nil {
		if err := home.MirrorRefusal(os.Getenv, wd, args); err != nil {
			fmt.Fprintln(os.Stderr, "lacia: "+err.Error())
			os.Exit(1)
		}
	}
	if commands, err := disk.OpenCommands(); err == nil {
		versions.RemoveSetAside(commands)
		commands.Close()
	}
	os.Exit(launch(os.Stderr, os.Getenv, args, start))
}

// start runs the binary in place of the launcher. It returns only when the
// binary could not be started; on Windows, where a program cannot take the
// place of another, it runs the binary and exits with its code.
func start(path string, args, env []string) error {
	return program.Lacia(path).Replace(args, env)
}

// candidate is a binary the launcher may start, and the version it is.
type candidate struct{ name, path string }

// launch starts the version in use, or the one before it, or the binary of
// the place before the versions, telling the person when it is not the
// first. It gives the exit code when none starts.
func launch(out io.Writer, getenv func(string) string, args []string, start func(string, []string, []string) error) int {
	dir := home.Versions(getenv)
	candidates := choose(out, dir)
	legacy := filepath.Join(home.Dir(getenv), "bin", "lacia"+platform.ExeSuffix)
	candidates = append(candidates, candidate{path: legacy})
	env := withoutLaunched(os.Environ())
	tried := ""
	for _, c := range candidates {
		if !isFile(c.path) {
			continue
		}
		label := c.name
		if label == "" {
			label = c.path
		}
		if tried != "" {
			fmt.Fprintf(out, "lacia: %sを起動できなかったので、%sで起動します。状態は、lacia --launcher-statusで見られます。\n", tried, label)
		}
		cenv := env
		if c.name != "" {
			cenv = append(cenv, versions.LaunchedEnv+"="+c.name)
		}
		err := start(c.path, args, cenv)
		if err == nil {
			// Windows ran the binary to its end with a code of 0.
			return 0
		}
		fmt.Fprintf(out, "lacia: %sを起動できませんでした: %v\n", label, err)
		tried = label
	}
	fmt.Fprintf(out, "lacia: レイシアの本体が見つかりません（%s）。次の1行で入れ直せます。\n    %s\n", dir, reinstall)
	if l := find(getenv); l.missing {
		fmt.Fprintln(out, l.text())
	}
	return 1
}

// choose gives the current version and the previous one, in that order.
// A current version that has not started after MaxAttempts tries is
// replaced by the previous one, which it tells; otherwise this start of it
// is counted until the binary marks it started.
func choose(out io.Writer, dir string) []candidate {
	s := versions.Store{Dir: dir}
	current, previous := s.Current(), s.Previous()
	if current != "" && s.Has(current) && !s.Started(current) {
		d, err := disk.OpenVersions(dir)
		if err == nil {
			defer d.Close()
			if s.Attempts(current) >= versions.MaxAttempts && previous != "" && previous != current && s.Has(previous) {
				if versions.Use(d, previous) == nil {
					fmt.Fprintf(out, "lacia: 新しいバージョン（%s）が%d回続けて起動しなかったので、1つ前のバージョン（%s）に戻しました。もう1度試すときは、lacia version use %sを実行してください。\n", current, versions.MaxAttempts, previous, current)
					current, previous = previous, current
				}
			} else {
				versions.Attempt(d, current)
			}
		}
	}
	var list []candidate
	for _, name := range []string{current, previous} {
		if name != "" && s.Has(name) && !(len(list) > 0 && list[0].name == name) {
			list = append(list, candidate{name, s.Binary(name)})
		}
	}
	if !s.Has(current) && len(list) > 0 {
		missing := "使うバージョンが決まっていない"
		if current != "" {
			missing = "使うバージョン（" + current + "）の実行ファイルがない"
		}
		fmt.Fprintf(out, "lacia: %sので、%sで起動します。状態は、lacia --launcher-statusで見られます。\n", missing, list[0].name)
	}
	return list
}

func withoutLaunched(env []string) []string {
	var out []string
	for _, kv := range env {
		if !strings.HasPrefix(kv, versions.LaunchedEnv+"=") {
			out = append(out, kv)
		}
	}
	return out
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// status tells, without the binary, what the launcher would start.
func status(out io.Writer, getenv func(string) string) {
	self, _ := os.Executable()
	fmt.Fprintf(out, "入口: %s（入口の形 %d）\n", self, launcherVersion)
	dir := home.Versions(getenv)
	s := versions.Store{Dir: dir}
	fmt.Fprintf(out, "バージョンの置き場所: %s\n", dir)
	describe := func(name string) string {
		switch {
		case name == "":
			return "ありません"
		case !s.Has(name):
			return name + "（実行ファイルがありません）"
		case s.Started(name):
			return name + "（起動を確かめました）"
		}
		return fmt.Sprintf("%s（まだ起動を確かめていません。試した回数 %d）", name, s.Attempts(name))
	}
	fmt.Fprintf(out, "使うバージョン: %s\n1つ前のバージョン: %s\n", describe(s.Current()), describe(s.Previous()))
	fmt.Fprintln(out, "置いてあるバージョン:")
	for _, e := range s.List() {
		fmt.Fprintf(out, "  %s（%s）\n", e.Name, e.Placed.Format("2006-01-02 15:04"))
	}
	legacy := filepath.Join(home.Dir(getenv), "bin", "lacia"+platform.ExeSuffix)
	fmt.Fprintf(out, "これまでの場所の実行ファイル: %s（%s）\n", legacy, map[bool]string{true: "あります", false: "ありません"}[isFile(legacy)])
	fmt.Fprintf(out, "端末の設定: %s\n%s\n", home.Settings(getenv).Path(), find(getenv).text())
}

// lacia is the lacia a command run here uses: the one it runs in, or else
// the one the settings of the machine name.
type lacia struct {
	root, profile string
	// here is whether the command runs in the lacia; missing, whether the
	// place the settings name is gone, as when the lacia was moved.
	here, missing bool
}

// find finds the lacia as the binary does: from where it runs up to the
// nearest directory with .lacia/config.json, or else the root of the
// profile LACIA_PROFILE or default names in the settings of the machine.
func find(getenv func(string) string) lacia {
	if wd, err := os.Getwd(); err == nil {
		if root, ok := home.Enclosing(wd); ok {
			return lacia{root: root, here: true}
		}
	}
	profile, root := records(home.Settings(getenv).Path(), getenv("LACIA_PROFILE"))
	if rest, ok := strings.CutPrefix(root, "~/"); ok {
		root = filepath.Join(home.User(getenv), rest)
	}
	_, err := os.Stat(root)
	return lacia{root: root, profile: profile, missing: root != "" && err != nil}
}

func (l lacia) text() string {
	switch {
	case l.here:
		return "記録の場所: " + l.root + "（いまいる場所のレイシアです）"
	case l.root == "":
		return "記録の場所: 端末の設定に書いていません。レイシアの中で実行すると、そのレイシアを使います"
	}
	text := "記録の場所: " + l.root
	if l.profile != "" {
		text += "（プロファイル " + l.profile + "）"
	}
	if l.missing {
		text += "\nlacia: 端末の設定に書いた記録の場所（" + l.root + "）が見つかりません。レイシアを移した場合は、新しい場所でlacia hereを実行してください"
	}
	return text
}

// records reads, from the settings of the machine, the profile that
// commands use and the root of the records they use outside them: the
// profile LACIA_PROFILE or default names, over the common part.
func records(settings, profile string) (string, string) {
	values := home.Profiles(settings)
	if values == nil {
		return "", ""
	}
	if values[profile] == nil || profile == "" {
		profile = values[""]["default"]
	}
	root := values[""]["root"]
	if r := values[profile]["root"]; profile != "" && r != "" {
		root = r
	}
	return profile, root
}
