package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/home"
)

// rootLine is a line "root = ..." of the file of the machine: the section
// it is in ("" for the common part), the place it names, and its index
// among the lines of the file.
type rootLine struct {
	section, root string
	index         int
}

// runHere writes the lacia where it runs into the file of the machine as
// the place of a lacia whose place is gone, as when the lacia was moved.
// On a machine whose file names no place, it names this one, so that
// commands run outside the lacia use it.
func runHere(args []string) error {
	fs := commandFlags("here")
	profile := fs.String("profile", "", "場所を書き換えるプロファイル。省くと、場所が見つからないものを書き換えます")
	yes := fs.Bool("yes", false, "尋ねずに書き換えます")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return usageError("here")
	}
	wd, err := os.Getwd()
	if err != nil {
		return err
	}
	here, ok := enclosingRecords(wd)
	if !ok {
		return errors.New("ここはレイシアの中ではありません。レイシアのディレクトリー（.lacia/config.jsonがあるところ）で実行してください")
	}
	if env := os.Getenv("LACIA_CONFIG"); env != "" {
		return fmt.Errorf("端末の設定は、環境変数LACIA_CONFIGが指す%sです。そのファイルのrootを直してください", env)
	}
	settings := home.Settings(os.Getenv)
	current, err := os.ReadFile(settings.Path())
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	text, change, err := hereChange(string(current), here, *profile)
	if err != nil || change == "" {
		if change == "" && err == nil {
			fmt.Printf("ここ（%s）は、すでに端末の設定（%s）に書いてあります。\n", here, settings.Path())
		}
		return err
	}
	fmt.Printf("端末の設定（%s）で、%s\n", settings.Path(), change)
	if !*yes {
		answer, err := newAsker().ask("書き換えてよろしいですか。yで書き換えます。", "", "--yes")
		if err != nil {
			return err
		}
		if answer != "y" && answer != "yes" {
			fmt.Println("書き換えずに止めました。")
			return nil
		}
	}
	// The file is written where it is read: ~/.config/lacia, or
	// ~/.lacia/config, which is made for a machine that has no file yet.
	dir, name := (*disk.Dir)(nil), filepath.Base(settings.Path())
	if fileExists(settings.Path()) {
		dir, err = disk.OpenMachineSettings(settings.Path())
	} else {
		dir, err = disk.OpenTools(home.Config(os.Getenv))
	}
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := dir.WriteFile(name, []byte(text), 0o600); err != nil {
		return err
	}
	fmt.Println("書き換えました。lacia configで、使う記録の場所を確かめられます。")
	return nil
}

// hereChange gives the file of the machine with here as the place of a
// lacia, and says what changed. It names the profile given, or else the
// one place in the file that is gone; a file that names no place gets one
// in its common part. The change is "" when the file names here already.
// A place that is still there is not replaced: the lacia there has not
// been moved, and lacia layout migrate is what moves one.
func hereChange(current, here, profile string) (string, string, error) {
	lines := strings.SplitAfter(current, "\n")
	roots, sections := rootLines(lines)
	for _, r := range roots {
		if home.SamePlace(r.root, here) && (profile == "" || r.section == profile) {
			return current, "", nil
		}
	}
	written := settingPath(here)
	var target *rootLine
	switch {
	case profile != "":
		if !sections[profile] {
			return "", "", fmt.Errorf("端末の設定に、プロファイル「%s」がありません", profile)
		}
		for i := range roots {
			if roots[i].section == profile {
				target = &roots[i]
			}
		}
		if target == nil {
			// The profile takes the common root now; it gets its own.
			at := profileHeading(lines, profile) + 1
			lines = append(lines[:at], append([]string{"root = " + written + "\n"}, lines[at:]...)...)
			return strings.Join(lines, ""), fmt.Sprintf("プロファイル%sの記録の場所に、%sを書き足します。", profile, written), nil
		}
	case len(roots) == 0:
		return appendMachineSetting(current, "root = "+written), fmt.Sprintf("記録の場所に、%sを書き足します。記録の外で実行したlaciaのコマンドも、この記録を使うようになります。", written), nil
	default:
		var gone []string
		for i := range roots {
			if !pathExists(roots[i].root) {
				target = &roots[i]
				gone = append(gone, roots[i].root)
			}
		}
		switch len(gone) {
		case 0:
			return "", "", errors.New("端末の設定に書いた記録の場所は、どれもあります。ほかのプロファイルの場所をここに変えるときは、--profileで名前を指定してください")
		case 1:
		default:
			return "", "", fmt.Errorf("場所が見つからない記録が%d件あります（%s）。--profileで、書き換えるプロファイルを指定してください", len(gone), strings.Join(gone, "、"))
		}
	}
	if pathExists(target.root) {
		return "", "", fmt.Errorf("プロファイル%sの記録の場所（%s）は、まだあります。そちらのレイシアを移してから実行してください", target.section, target.root)
	}
	lines[target.index] = "root = " + written + "\n"
	which := "記録の場所"
	if target.section != "" {
		which = "プロファイル" + target.section + "の記録の場所"
	}
	return strings.Join(lines, ""), fmt.Sprintf("%sを、見つからない%sから、ここ（%s）に書き換えます。", which, target.root, written), nil
}

// rootLines finds the lines that name a root, and the sections of the file.
func rootLines(lines []string) ([]rootLine, map[string]bool) {
	var roots []rootLine
	sections := map[string]bool{}
	section := ""
	for i, raw := range lines {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = strings.TrimSpace(line[1 : len(line)-1])
			sections[section] = true
			continue
		}
		name, value, ok := strings.Cut(line, "=")
		if ok && !strings.HasPrefix(line, "#") && strings.TrimSpace(name) == "root" {
			roots = append(roots, rootLine{section: section, root: resolvePath("", strings.TrimSpace(value)), index: i})
		}
	}
	return roots, sections
}

func profileHeading(lines []string, profile string) int {
	for i, raw := range lines {
		if strings.TrimSpace(raw) == "["+profile+"]" {
			if !strings.HasSuffix(raw, "\n") {
				lines[i] += "\n"
			}
			return i
		}
	}
	return len(lines) - 1
}

// settingPath writes a place under the home directory with ~/, as the
// owner writes it.
func settingPath(dir string) string {
	if user, err := os.UserHomeDir(); err == nil {
		if rel, err := filepath.Rel(user, dir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") && !filepath.IsAbs(rel) {
			return "~/" + filepath.ToSlash(rel)
		}
	}
	return dir
}
