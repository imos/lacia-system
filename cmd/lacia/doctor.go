package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/imos/lacia-system/internal/calendar"
	"github.com/imos/lacia-system/internal/doctor"
	"github.com/imos/lacia-system/internal/home"
	"github.com/imos/lacia-system/internal/task"
)

// runDoctor checks the shape of the record repository and says what is
// wrong. It changes nothing.
func runDoctor(args []string) error {
	if len(args) > 0 && args[0] == "local" {
		return runDoctorLocal(args[1:])
	}
	fs := commandFlags("doctor")
	root := fs.String("root", "", "記録のリポジトリー")
	state := fs.String("state", "", "この記録を使うサーバーの状態ディレクトリー。指定すると会話の最終利用も点検します")
	links := fs.Bool("links", false, "Markdownのリンク（相対パスと画面のURL）の先があるかも確かめます")
	config := fs.String("config", "", "サーバーの設定ファイルです。指定すると、祝日の表示設定も点検します")
	profile := fs.String("profile", "", "サーバーの設定にあるプロファイル")
	holidays := fs.String("calendar-holidays", "jp", "日本の祝日を表示するときはjp、表示しないときはoffを指定します")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir, err := findRoot(*root)
	if err != nil {
		return err
	}
	if *config != "" {
		if _, err := (configSource{path: *config, profile: *profile, only: "calendar-holidays"}).apply(fs); err != nil {
			return err
		}
	} else if *profile != "" {
		return fmt.Errorf("--profileは--configと一緒に使ってください")
	}
	if conf := filepath.Join(dir, recordsConfig); fileExists(conf) {
		if _, err := (configSource{path: conf, only: "calendar-holidays"}).apply(fs); err != nil {
			return err
		}
	}
	hide, err := calendar.HolidaySetting(*holidays)
	if err != nil {
		return err
	}
	context, err := stateLintContext(*state)
	if err != nil {
		return err
	}
	report := doctor.CheckWithState(dir, *links, context)
	if !hide {
		loc := task.JST
		if cfg, err := task.LoadConfig(dir); err == nil {
			loc = cfg.Location()
		}
		if note := calendar.HolidayDataNote(time.Now().In(loc)); note != "" {
			report.Notes = append(report.Notes, note)
		}
	}
	for _, e := range report.Errors {
		fmt.Println("誤り: " + e)
	}
	for _, n := range report.Notes {
		fmt.Println("お知らせ: " + n)
	}
	fmt.Printf("点検しました。誤りは%d件、お知らせは%d件です。\n", len(report.Errors), len(report.Notes))
	machine, profileName, profileFrom := *config, *profile, "コマンドライン"
	if settings := home.Settings(os.Getenv); machine == "" && fileExists(settings.Path()) {
		machine = settings.Path()
		profileName, profileFrom, _ = chosenProfile(machine, dir)
	}
	fmt.Printf("\nこの端末のファイルの場所\n%s", placesText(machine, "", profileName, profileFrom))
	places, fixes := laciasText(machine, dir)
	fmt.Print(places)
	if hint := oldLayoutHint(os.Getenv); hint != "" {
		fmt.Println("お知らせ: " + hint)
	}
	if setUpHere(dir) {
		c, err := loadServeConfig([]string{"--root", dir})
		if err != nil {
			return err
		}
		fixes += machineReport(os.Stdout, c)
	}
	switch {
	case len(report.Errors) > 0:
		return fmt.Errorf("記録の形に、誤りが%d件あります", len(report.Errors))
	case fixes > 0:
		return fmt.Errorf("この端末に、直すことが%d件あります", fixes)
	}
	return nil
}

// laciasText tells where the server of the records at root keeps its state
// and logs, and whether each lacia the file of the machine names is in its
// place, with how many of them need a fix.
func laciasText(machine, root string) (string, int) {
	var b strings.Builder
	runtime := home.Runtime(os.Getenv, root)
	where := "レイシアの中です"
	if runtime == home.Dir(os.Getenv) {
		where = "これまでの場所です。" + filepath.Join(root, "local", "runtime") + "があれば、そちらを使います"
	}
	fmt.Fprintf(&b, "状態とログ（設定のstateで指定しないとき）: %s（%s）\n", runtime, where)
	fixes := 0
	if info, err := os.Lstat(filepath.Join(root, "local", "runtime")); err == nil && !info.IsDir() {
		fmt.Fprintf(&b, "  直すこと: %sが、ディレクトリーではありません。状態とログは、これまでの場所に置いています。\n", filepath.Join(root, "local", "runtime"))
		fixes++
	}
	if machine == "" {
		return b.String(), fixes
	}
	lacias, err := registeredLacias(machine)
	if err != nil {
		fmt.Fprintf(&b, "登録したレイシア: 読めませんでした（%v）\n", err)
		return b.String(), fixes + 1
	}
	for _, l := range lacias {
		name := l.Name
		if name == "" {
			name = "共通の部分"
		}
		if l.Mirror {
			name += "、読むためだけ"
		}
		state := "あります"
		if !pathExists(filepath.Join(l.Root, task.ConfigFile)) {
			state = "見つかりません。移した場合は、新しい場所でlacia hereを実行してください"
			fixes++
		}
		fmt.Fprintf(&b, "登録したレイシア（%s）: %s（%s）\n", name, l.Root, state)
	}
	return b.String(), fixes
}
