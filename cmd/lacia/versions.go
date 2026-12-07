package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/effect/program"
	"github.com/imos/lacia-system/internal/home"
	"github.com/imos/lacia-system/internal/platform"
	"github.com/imos/lacia-system/internal/versions"
)

// launcherFile is the launcher the builds put beside the binary, which
// lacia setup places at ~/.local/bin/lacia.
const launcherFile = "lacia-launcher" + platform.ExeSuffix

// markLaunched puts the mark that this version started, when the launcher
// started it, so that the launcher keeps it (versions.MarkStarted).
func markLaunched() {
	name := os.Getenv(versions.LaunchedEnv)
	if name == "" {
		return
	}
	// What this command starts is not the version the launcher counted.
	os.Unsetenv(versions.LaunchedEnv)
	versions.MarkStarted(home.Versions(os.Getenv), name)
}

// lastingSelf is os.Executable for what outlives this run, such as the
// hooks, PATH and LACIA_BIN of a conversation: the launcher at
// ~/.local/bin/lacia when this binary is a version the launcher started, so
// that they keep working after an update removes this version
// (versions.Lasting).
func lastingSelf() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	return versions.Lasting(self, home.Versions(os.Getenv), filepath.Join(userBin(), "lacia"+platform.ExeSuffix)), nil
}

// versionLabel is the first part of the name of this binary in the store:
// the release, or the commit it was built from.
func versionLabel() string {
	if release != "" {
		return release
	}
	label := "dev"
	if info, ok := debug.ReadBuildInfo(); ok {
		modified := false
		for _, s := range info.Settings {
			switch s.Key {
			case "vcs.revision":
				label = s.Value[:min(12, len(s.Value))]
			case "vcs.modified":
				modified = s.Value == "true"
			}
		}
		if modified {
			label += "-dirty"
		}
	}
	return label
}

// installVersion puts self in the store as the version in use, marked as
// started since it is running, and keeps the store to its size.
func installVersion(self string) (string, error) {
	d, err := disk.OpenVersions(home.Versions(os.Getenv))
	if err != nil {
		return "", err
	}
	defer d.Close()
	name, err := versions.Add(d, versionLabel(), self)
	if err != nil {
		return "", err
	}
	if err := versions.Use(d, name); err != nil {
		return "", err
	}
	versions.MarkStarted(d.Path(), name)
	versions.Prune(d)
	return name, nil
}

// placeLauncher puts the launcher built beside self at ~/.local/bin/lacia,
// unless the one there is of the same form or newer. It reports whether a
// launcher is in place. Without one beside self, as from a release before
// the launcher, it puts nothing.
func placeLauncher(self string) (bool, error) {
	commands, err := disk.OpenCommands()
	if err != nil {
		return false, err
	}
	defer commands.Close()
	name := "lacia" + platform.ExeSuffix
	installed := 0
	if info, err := commands.Lstat(name); err == nil && info.Mode().IsRegular() {
		installed = launcherForm(filepath.Join(commands.Path(), name))
	}
	source := filepath.Join(filepath.Dir(self), launcherFile)
	if !fileExists(source) || installed >= launcherForm(source) {
		// A launcher in place stays when this build brought none.
		return installed > 0, nil
	}
	f, err := os.Open(source)
	if err != nil {
		return false, err
	}
	defer f.Close()
	if err := versions.SetAside(commands, name); err != nil {
		return false, err
	}
	return true, commands.WriteFrom(name, f, 0o755)
}

// launcherForm asks a launcher for its form; anything else, such as a link
// to the binary itself, is of none.
func launcherForm(path string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := program.Lacia(path).Output(ctx, "", "--launcher-version")
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(out)))
	return n
}

// sameContent reports whether the two files hold the same bytes.
func sameContent(a, b string) bool {
	sum := func(path string) []byte {
		f, err := os.Open(path)
		if err != nil {
			return nil
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return nil
		}
		return h.Sum(nil)
	}
	x, y := sum(a), sum(b)
	return x != nil && bytes.Equal(x, y)
}

// runVersionCommand is lacia version with a subcommand: list, use and
// install.
func runVersionCommand(args []string) error {
	switch args[0] {
	case "list":
		if len(args) != 1 {
			return usageError("version")
		}
		listVersions(os.Stdout)
		return nil
	case "use":
		if len(args) != 2 {
			return usageError("version")
		}
		return useVersion(args[1])
	case "install":
		if len(args) != 1 {
			return usageError("version")
		}
		return installThis()
	}
	return usageError("version")
}

func listVersions(out io.Writer) {
	s := versions.Store{Dir: home.Versions(os.Getenv)}
	current, previous := s.Current(), s.Previous()
	fmt.Fprintf(out, "バージョンの置き場所: %s\n", s.Dir)
	for _, e := range s.List() {
		mark := ""
		switch e.Name {
		case current:
			mark = "（使うバージョン）"
		case previous:
			mark = "（1つ前のバージョン）"
		}
		if !e.Started {
			mark += "（まだ起動を確かめていません）"
		}
		fmt.Fprintf(out, "  %s  %s%s\n", e.Placed.Format("2006-01-02 15:04"), e.Name, mark)
	}
	if current == "" {
		fmt.Fprintln(out, "使うバージョンは、まだ決まっていません。")
	}
}

// useVersion makes the version the one in use, by hand, and copies it to
// the place before the versions, which the server started at login runs.
func useVersion(name string) error {
	d, err := disk.OpenVersions(home.Versions(os.Getenv))
	if err != nil {
		return err
	}
	defer d.Close()
	s := versions.Store{Dir: d.Path()}
	if name == "--previous" {
		if name = s.Previous(); name == "" {
			return fmt.Errorf("1つ前のバージョンがありません。lacia version listで、置いてあるバージョンを見られます")
		}
	}
	if err := versions.Use(d, name); err != nil {
		return err
	}
	tools, err := disk.OpenTools(home.Dir(os.Getenv))
	if err != nil {
		return err
	}
	defer tools.Close()
	unlock, err := acquireInstallLock(tools)
	if err != nil {
		return err
	}
	defer unlock()
	if !sameContent(filepath.Join(tools.Path(), installedBinary), s.Binary(name)) {
		if err := replaceBinary(tools, s.Binary(name)); err != nil {
			return err
		}
	}
	fmt.Printf("使うバージョンを%sにしました（1つ前は%s）。動いているサーバーは、lacia restart --when-idleで切り替わります。\n", name, orNone(s.Previous()))
	return nil
}

// installThis puts this binary in place as lacia setup does, without
// touching the records or what keeps the server running. A deployment
// that copies the binary in, such as a Pod, runs it.
func installThis() error {
	tools, err := disk.OpenTools(home.Dir(os.Getenv))
	if err != nil {
		return err
	}
	defer tools.Close()
	unlock, err := acquireInstallLock(tools)
	if err != nil {
		return err
	}
	defer unlock()
	bin, _, launcher, err := installBinary(tools)
	if err != nil {
		return err
	}
	restorePath, err := putOnPath(bin, launcher)
	if err != nil {
		return err
	}
	restorePath()
	name := versions.Store{Dir: home.Versions(os.Getenv)}.Current()
	fmt.Printf("%sを使うバージョンとして置きました。動いているサーバーは、起動し直すと切り替わります。\n", name)
	return nil
}

// removeVersions takes away, for lacia uninstall, the launcher and the
// versions. Other files in the directory of the versions are left.
func removeVersions() error {
	commands, err := disk.OpenCommands()
	if err != nil {
		return err
	}
	defer commands.Close()
	name := "lacia" + platform.ExeSuffix
	if info, err := commands.Lstat(name); err == nil && info.Mode().IsRegular() && launcherForm(filepath.Join(commands.Path(), name)) > 0 {
		if err := commands.Remove(name); err != nil {
			return err
		}
	}
	d, err := disk.OpenVersions(home.Versions(os.Getenv))
	if err != nil {
		return err
	}
	defer d.Close()
	for _, file := range []string{"current", "previous"} {
		if err := d.Remove(file); err != nil {
			return err
		}
	}
	return d.RemoveAll("versions")
}
