// Command lacia is the single binary of the Lacia system: the task
// commands, the web server and the helpers all live here.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/imos/lacia-system/internal/builtin"
	"github.com/imos/lacia-system/internal/home"
	"github.com/imos/lacia-system/internal/schedule"
	"github.com/imos/lacia-system/internal/task"
)

func commandFlags(name string) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "lacia %sのオプション\n", name)
		fs.PrintDefaults()
	}
	return fs
}

func main() {
	builtin.Release = release
	markLaunched()
	noticeRulesChange(os.Args[1:], os.Stderr)
	if err := run(os.Args[1:]); err != nil {
		if !errors.Is(err, flag.ErrHelp) {
			fmt.Fprintln(os.Stderr, "lacia: "+err.Error())
		}
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 || args[0] == "help" || args[0] == "-h" || args[0] == "--help" {
		fmt.Print(helpText())
		return nil
	}
	if wd, err := os.Getwd(); err == nil {
		if err := home.MirrorRefusal(os.Getenv, wd, args); err != nil {
			return err
		}
	}
	// The name the texts call the owner by. A command that is given its
	// repository another way (serve --root) sets it again.
	if root, err := findRoot(""); err == nil {
		task.SetOwner(root)
	} else {
		task.SetOwner("")
	}
	if c, ok := findCommand(args[0]); ok {
		return c.run(args[1:])
	}
	return fmt.Errorf("%qというコマンドはありません。lacia helpで一覧を見られます", args[0])
}

// findRoot locates the task repository: an explicit path wins, then the
// environment, then the nearest ancestor that looks like one, and last the
// root in the settings of the machine, so that lacia works outside the
// records too.
func findRoot(explicit string) (string, error) {
	for _, candidate := range []string{explicit, os.Getenv("LACIA_TASKS")} {
		if candidate != "" {
			return filepath.Abs(resolvePath("", candidate))
		}
	}
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if root, ok := enclosingRecords(dir); ok {
		return root, nil
	}
	root, err := machineRoot()
	if err != nil {
		return "", err
	}
	if root != "" {
		if !pathExists(root) {
			return "", movedRecords("端末の設定（"+home.Settings(os.Getenv).Path()+"）", root)
		}
		return filepath.Abs(root)
	}
	return "", fmt.Errorf("記録のリポジトリーが見つかりません。記録の中で実行するか、--rootかLACIA_TASKSで指定してください。端末の設定（%s）に「root = 記録の場所」と書くと、記録の外でも使えます", home.Settings(os.Getenv).Tools)
}

func enclosingRecords(dir string) (string, bool) {
	for {
		if _, err := os.Stat(filepath.Join(dir, task.ConfigFile)); err == nil {
			return dir, true
		}
		for _, area := range task.DefaultAreas {
			if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(task.AreaDir(area)), "tasks")); err == nil && info.IsDir() {
				return dir, true
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}

// machineRoot is the root in the file of the machine, or "" when it has
// none: the root of the profile chosen as a server would choose it
// (LACIA_PROFILE, or default), over the root of the common part.
func machineRoot() (string, error) {
	return machineSetting("root")
}

// machineSetting reads one setting from the file of the machine, with the
// lines of the chosen profile over the common ones. A path written with ~/
// is made whole. It is "" when the file or the setting is missing.
func machineSetting(name string) (string, error) {
	path := home.Settings(os.Getenv).Path()
	if !fileExists(path) {
		return "", nil
	}
	profile, _, err := chosenProfile(path, "")
	if err != nil {
		return "", err
	}
	o := serveOptions()
	if _, err := (configSource{path: path, profile: profile, only: name}).apply(o.fs); err != nil || o.value(name) == "" {
		return "", err
	}
	return resolvePath("", o.value(name)), nil
}

// requireCurrentRecords stops a command before it reads or writes records of
// an older layout.
// commandText joins the arguments into one text. With no arguments, or with
// "-", it reads standard input instead.
func commandText(args []string) (string, error) {
	text := strings.Join(args, " ")
	if text != "" && text != "-" {
		return text, nil
	}
	data, err := io.ReadAll(os.Stdin)
	return string(data), err
}

func requireCurrentRecords(root string) error {
	cfg, err := task.LoadConfig(root)
	if err != nil {
		return err
	}
	return cfg.RequireCurrentFormat()
}

// runSchedules lists the scheduled jobs and reports definitions that
// cannot be used, so a mistake is found before the time comes.
func runSchedules(args []string) error {
	fs := commandFlags("schedules")
	root := fs.String("root", "", "記録のリポジトリー")
	if err := fs.Parse(args); err != nil {
		return err
	}
	dir, err := findRoot(*root)
	if err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return showSchedule(dir, fs.Arg(0), *root == "")
	}
	broken, nightOff := 0, ""
	jobs := schedule.Load(dir)
	if cfg, err := loadServeConfig([]string{"--root", dir}); err == nil {
		records, _ := task.LoadConfig(dir)
		if def, err := nightDefinition(cfg, records.Location()); err == nil {
			if nightOff = nightStopped(cfg, def); nightOff != "" {
				nightOff = "この端末の設定から読むと、" + nightOff
			}
			// The settings of this machine are not those of the server
			// that runs the night, when another one keeps these records.
			if server := apiForRoot(dir); *root == "" && server != "" {
				var got struct {
					Enabled  *bool
					Schedule string
				}
				if server.readTask("/api/routines/"+task.NightRoutineID+"/definition", &got) == nil && got.Enabled != nil {
					def.Enabled, def.Schedule, def.Err, nightOff = *got.Enabled, got.Schedule, "", ""
				}
			}
			jobs = append([]schedule.Job{def.Job}, jobs...)
		}
	}
	for _, job := range jobs {
		lane := "窓口"
		if job.ID == task.NightRoutineID {
			lane = "夜の処理専用"
		} else if job.Builtin && job.To != "" {
			lane = "宛先の端末が実行"
		} else if job.Builtin {
			lane = "サーバーが実行"
		} else if job.Side {
			lane = "定期処理用"
		}
		switch {
		case job.Err != "":
			broken++
			fmt.Printf("%-28s定義に問題があります: %s\n", job.Name, job.Err)
		case !job.Enabled && job.ID == task.NightRoutineID && nightOff != "":
			fmt.Printf("%-28s止めてあります。%s\n", job.Name, nightOff)
		case !job.Enabled:
			fmt.Printf("%-28s止めてあります\n", job.Name)
		default:
			fmt.Printf("%-28s %s（%s）%s\n", job.Name, job.When(), lane, job.Title)
			if plan := job.Plan(time.Now()); plan != "" {
				fmt.Println("  " + strings.ReplaceAll(plan, "\n", "\n  "))
			}
		}
	}
	for _, note := range schedule.Notes(dir) {
		fmt.Println("お知らせ: " + note.Text)
	}
	if broken > 0 {
		return fmt.Errorf("%d件の定義に問題があります", broken)
	}
	return nil
}

// showSchedule prints one definition as the server runs it, and as this binary
// reads it when the server cannot be asked.
func showSchedule(dir, name string, ask bool) error {
	if server := apiForRoot(dir); ask && server != "" {
		var got struct{ Text string }
		err := server.readTask("/api/routines/"+url.PathEscape(name)+"/definition", &got)
		if err == nil {
			fmt.Print(got.Text)
			return nil
		}
		fmt.Printf("%v\n\n", err)
	}
	if ask {
		fmt.Print("サーバーに尋ねられなかったので、この端末のlaciaと手元の記録から読みました。サーバーが動かす定義とは、バージョンが違うかもしれません。\n\n")
	}
	cfg, err := task.LoadConfig(dir)
	if err != nil {
		return err
	}
	if strings.EqualFold(name, task.NightRoutineID) {
		settings, err := loadServeConfig([]string{"--root", dir})
		if err != nil {
			return err
		}
		definition, err := nightDefinition(settings, cfg.Location())
		if err != nil {
			return err
		}
		fmt.Print(definition.Text(version(), time.Now()))
		return nil
	}
	definition, ok := schedule.Define(dir, name, cfg.Location())
	if !ok {
		return fmt.Errorf("%qという定期タスクは見つかりません。lacia schedulesで一覧を見られます", name)
	}
	fmt.Print(definition.Text(version(), time.Now()))
	return nil
}
