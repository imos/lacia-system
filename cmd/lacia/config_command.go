package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/imos/lacia-system/internal/home"
)

// release is the version a release build is made as
// (-ldflags "-X main.release=v1.2.3"). A build from a clone has none.
var release string

// runVersion tells the version and the commit the binary was built from.
func runVersion(args []string) error {
	if len(args) > 0 {
		return runVersionCommand(args)
	}
	name := release
	if name == "" {
		name = "開発版（リリースではないビルド）"
	}
	fmt.Println("lacia " + name)
	if rev := version(); rev != "" {
		fmt.Println("コミット: " + rev)
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		for _, s := range info.Settings {
			if s.Key == "vcs.time" {
				fmt.Println("コミットの日時: " + s.Value)
			}
		}
		fmt.Println("Go: " + info.GoVersion)
	}
	if path, err := os.Executable(); err == nil {
		fmt.Println("実行ファイル: " + path)
	}
	return nil
}

// runConfig shows each setting of lacia serve with its value and where the
// value came from, read as the server would read them with the same
// arguments. It only reads.
func runConfig(args []string) error {
	c, err := loadServeConfig(args)
	if err != nil {
		return err
	}
	// One name prints its value alone, for a script such as lacia-browse.
	if rest := c.fs.Args(); len(rest) > 0 {
		if _, ok := settingNamed(rest[0]); len(rest) > 1 || !ok {
			return fmt.Errorf("%sという設定はありません。lacia configで一覧を見られます", strings.Join(rest, " "))
		}
		fmt.Println(c.value(rest[0]))
		return nil
	}
	recordsFile := filepath.Join(c.root, recordsConfig)
	if !fileExists(recordsFile) {
		recordsFile += "（ありません）"
	}
	fmt.Printf("%s記録の設定: %s\n道具の置き場所: %s\n\n", placesText(*c.str("config"), c.origin["config"], *c.str("profile"), c.origin["profile"]), recordsFile, home.Dir(os.Getenv))
	fmt.Printf("会話の道具\n  %s\n\n夜の処理\n  %s\n  これは、いまのシェルのPATHでClaude CodeとCodexを探した結果です。サーバーは、サーバーのPATHで探します。\n", agentsSummary(c), nightSummary(c))
	fmt.Print("\n値のあとのかっこは、その値を決めた場所です。かっこのない値は、指定がないときの値です。\n")
	group := ""
	for _, s := range serveSettings {
		if s.group != group {
			group = s.group
			fmt.Printf("\n%s\n", group)
		}
		value := c.value(s.name)
		if value == "" {
			value = "（なし）"
		}
		if from := c.origin[s.name]; from != "" {
			value += "（" + from + "）"
		}
		fmt.Printf("  %s = %s\n", s.name, value)
	}
	return nil
}

// placesText tells which files of the machine are read, and whether each
// lies in the new place (~/.config/lacia) or in the place so far
// (~/.lacia/config). config is the file of the settings in use, if any.
func placesText(config, configFrom, profile, profileFrom string) string {
	var b strings.Builder
	settings, logins := home.Settings(os.Getenv), home.Logins(os.Getenv)
	if config == "" {
		fmt.Fprintf(&b, "端末の設定: ありません（新しい場所は%s、これまでの場所は%sです）\n", settings.User, settings.Tools)
	} else {
		place := settings.Place(config)
		if configFrom != "デフォルトの場所" && configFrom != "" {
			place = configFrom
		}
		fmt.Fprintf(&b, "端末の設定: %s（%s）%s\n", config, place, linkedTo(config))
	}
	if path := logins.Path(); fileExists(path) {
		place := logins.Place(path)
		if os.Getenv("LACIA_CONFIG_DIR") != "" {
			place = "環境変数LACIA_CONFIG_DIR"
		}
		fmt.Fprintf(&b, "ログインの一覧: %s（%s）%s\n", path, place, linkedTo(path))
	} else {
		fmt.Fprintf(&b, "ログインの一覧: ありません\n")
	}
	secrets, missing := filepath.Join(home.UserConfig(os.Getenv), "secrets"), ""
	if !pathExists(secrets) {
		missing = "（まだありません）"
	}
	if profile != "" {
		fmt.Fprintf(&b, "秘密: %s、なければ%sから探します%s\n", filepath.Join(secrets, profile), secrets, missing)
	} else {
		fmt.Fprintf(&b, "秘密: %sから探します%s\n", secrets, missing)
	}
	switch src, err := sourceDir(); {
	case err != nil:
		fmt.Fprintf(&b, "本体のソース: %v\n", err)
	case pathExists(src):
		fmt.Fprintf(&b, "本体のソース: %s%s\n", src, linkedTo(src))
	default:
		fmt.Fprintf(&b, "本体のソース: ありません（リリースから入れた端末です）\n")
	}
	if profile != "" {
		fmt.Fprintf(&b, "プロファイル: %s（%s）\n", profile, profileFrom)
	}
	return b.String()
}

// linkedTo names the file a path leads to through links, when it is
// another, as the settings of a Mac reach ~/.lacia/config by ~/.config/lacia.
func linkedTo(path string) string {
	real, err := filepath.EvalSymlinks(path)
	if abs, absErr := filepath.Abs(path); err != nil || absErr != nil || real == abs {
		return ""
	}
	return "。リンクの先は" + real + "です"
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
