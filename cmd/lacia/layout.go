package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/effect/program"
	"github.com/imos/lacia-system/internal/home"
)

// layoutJournal is what lacia layout migrate did, kept beside the versions
// (outside every place that moves), so that --undo takes it back.
type layoutJournal struct {
	Started  time.Time      `json:"started"`
	Finished time.Time      `json:"finished,omitzero"`
	Home     string         `json:"home"`
	Done     []layoutStep   `json:"done"`
	Repairs  []layoutRepair `json:"repairs"`
	Repaired bool           `json:"repaired"`
	Notifier bool           `json:"notifier"`
	Serve    bool           `json:"serve"`
	Agent    bool           `json:"agent"`
}

const layoutJournalFile = "layout/migrate.json"

func runLayout(args []string) error {
	if len(args) == 0 || args[0] != "migrate" {
		return usageError("layout")
	}
	fs := commandFlags("layout migrate")
	check := fs.Bool("check", false, "移す前の確認だけをします。何も動かしません")
	undo := fs.Bool("undo", false, "移したものを、元の場所へ戻します")
	yes := fs.Bool("yes", false, "尋ねずに進めます")
	if err := fs.Parse(args[1:]); err != nil {
		return err
	}
	if fs.NArg() != 0 || *check && *undo {
		return usageError("layout")
	}
	ctx := context.Background()
	if *undo {
		return undoLayout(ctx, *yes)
	}
	if !*check {
		if j, err := readLayoutJournal(); err == nil && j.Finished.IsZero() {
			return errors.New("前に移したときに、途中で止まった記録があります。lacia layout migrate --undoで戻してから、もう1度実行してください")
		}
	}
	p, err := planLayout(ctx, os.Getenv)
	if err != nil {
		return err
	}
	if len(p.Steps) == 0 && len(p.Repairs) == 0 {
		fmt.Println("この端末は、すでに新しい置き場所です。移すものはありません。")
		for _, k := range p.kept {
			fmt.Println("  " + k)
		}
		return nil
	}
	if *check {
		return reportLayout(ctx, os.Stdout, p)
	}
	fmt.Println("次のとおりに移します。")
	writeLayoutSteps(os.Stdout, p)
	if !*yes {
		answer, err := newAsker().ask("会話を閉じてから進めてください。移してよろしければ、yesと入力してください。", "", "--yes")
		if err != nil {
			return err
		}
		if answer != "yes" {
			fmt.Println("何も動かさずに止めました。")
			return nil
		}
	}
	return migrateLayout(ctx, p)
}

// migrateLayout stops the residents, applies the steps, joins the worktrees
// again and starts the residents. Each step goes into the journal as soon
// as it is done; a failure stops there, to be taken back with --undo.
func migrateLayout(ctx context.Context, p *layoutPlan) error {
	start := time.Now()
	homeDir, journalDir, err := openLayoutDirs(p.home)
	if err != nil {
		return err
	}
	defer homeDir.Close()
	defer journalDir.Close()
	if done, err := readLayoutJournal(); err == nil {
		// A move finished before is kept beside, out of the way of --undo.
		if err := journalDir.Rename(layoutJournalFile, "layout/done-"+done.Started.Format("20060102-150405")+".json"); err != nil {
			return err
		}
	}
	j := &layoutJournal{Started: start, Home: p.home, Repairs: p.Repairs, Notifier: p.notifier, Serve: p.serve, Agent: p.agent}
	if err := saveLayoutJournal(journalDir, j); err != nil {
		return err
	}
	running, err := stopResidents(ctx, j)
	if err != nil {
		return err
	}
	for _, s := range p.Steps {
		fmt.Println("  " + s.What)
		if err := s.apply(ctx, homeDir); err != nil {
			return fmt.Errorf("%sところで止まりました。lacia layout migrate --undoで、ここまでに移したものを戻せます: %w", s.What, err)
		}
		j.Done = append(j.Done, s)
		if err := saveLayoutJournal(journalDir, j); err != nil {
			return err
		}
	}
	missing, err := repairWorktrees(ctx, p.Repairs, false)
	if err != nil {
		return fmt.Errorf("作業ツリーをつなぎ直せませんでした。lacia layout migrate --undoで戻せます: %w", err)
	}
	j.Repaired, j.Finished = true, time.Now()
	if err := saveLayoutJournal(journalDir, j); err != nil {
		return err
	}
	if err := startResidents(ctx, j, running); err != nil {
		return err
	}
	fmt.Printf("移し終えました（%s）。\n", time.Since(start).Round(time.Second))
	if missing > 0 {
		fmt.Printf("つなぎ直したあとも見つからない作業ツリーが%d個あります。git worktree listで確かめてください。\n", missing)
	}
	fmt.Println("このあと、次のことをしてください。")
	fmt.Printf("  CodexとClaude Codeで、%sを信頼する場所にします（そこで初めて起動したときに尋ねられます）。\n", p.newRoot)
	fmt.Println("  lacia doctorで、新しい場所から読んでいることを確かめます。")
	fmt.Println("  古い場所のリンクは、しばらく残しておきます。消すのは、問題が起きていないことを確かめてからにします。")
	fmt.Println("  元に戻すときは、lacia layout migrate --undoを実行します。")
	return nil
}

// undoLayout takes back what the journal says was done, the last first.
func undoLayout(ctx context.Context, yes bool) error {
	j, err := readLayoutJournal()
	if errors.Is(err, fs.ErrNotExist) {
		return errors.New("移したときの記録がないので、戻すものはありません")
	}
	if err != nil {
		return err
	}
	fmt.Printf("%sに移したものを、元の場所へ戻します。\n", j.Started.Format("2006-01-02 15:04"))
	for _, s := range slices.Backward(j.Done) {
		fmt.Println("  " + s.What + "（これを戻します）")
	}
	if !yes {
		answer, err := newAsker().ask("戻してよろしければ、yesと入力してください。", "", "--yes")
		if err != nil {
			return err
		}
		if answer != "yes" {
			fmt.Println("何も戻さずに止めました。")
			return nil
		}
	}
	homeDir, journalDir, err := openLayoutDirs(j.Home)
	if err != nil {
		return err
	}
	defer homeDir.Close()
	defer journalDir.Close()
	running, err := stopResidents(ctx, j)
	if err != nil {
		return err
	}
	for len(j.Done) > 0 {
		s := j.Done[len(j.Done)-1]
		if err := s.undo(ctx, homeDir); err != nil {
			return fmt.Errorf("「%s」を戻せませんでした。直してから、もう1度lacia layout migrate --undoを実行してください: %w", s.What, err)
		}
		j.Done = j.Done[:len(j.Done)-1]
		if err := saveLayoutJournal(journalDir, j); err != nil {
			return err
		}
	}
	if j.Repaired {
		if _, err := repairWorktrees(ctx, j.Repairs, true); err != nil {
			return err
		}
	}
	if err := journalDir.Rename(layoutJournalFile, "layout/undone-"+time.Now().Format("20060102-150405")+".json"); err != nil {
		return err
	}
	if err := startResidents(ctx, j, running); err != nil {
		return err
	}
	fmt.Println("元の場所へ戻しました。")
	return nil
}

func openLayoutDirs(h string) (*disk.Dir, *disk.Dir, error) {
	homeDir, err := disk.OpenHome()
	if err != nil {
		return nil, nil, err
	}
	if real, err := filepath.EvalSymlinks(homeDir.Path()); err != nil || real != h {
		homeDir.Close()
		return nil, nil, fmt.Errorf("ホームの場所（%s）が、移す記録の場所（%s）と違います", homeDir.Path(), h)
	}
	journalDir, err := disk.OpenVersions(home.Versions(os.Getenv))
	if err != nil {
		homeDir.Close()
		return nil, nil, err
	}
	return homeDir, journalDir, nil
}

func readLayoutJournal() (*layoutJournal, error) {
	data, err := os.ReadFile(filepath.Join(home.Versions(os.Getenv), filepath.FromSlash(layoutJournalFile)))
	if err != nil {
		return nil, err
	}
	var j layoutJournal
	return &j, json.Unmarshal(data, &j)
}

func saveLayoutJournal(dir *disk.Dir, j *layoutJournal) error {
	return dir.WriteJSON(layoutJournalFile, j)
}

// rel names path within the home, which every step lies in.
func rel(d *disk.Dir, path string) (string, error) {
	h, err := filepath.EvalSymlinks(d.Path())
	if err != nil {
		return "", err
	}
	r, err := filepath.Rel(h, path)
	if err != nil || r == "." || strings.HasPrefix(r, "..") {
		return "", fmt.Errorf("%sは、ホームの中にありません", path)
	}
	return r, nil
}

func (s layoutStep) apply(ctx context.Context, d *disk.Dir) error {
	if s.Kind == "git-config" {
		_, err := program.Git().Output(ctx, s.To, "config", "core.hooksPath", s.New)
		return err
	}
	from, to, err := stepNames(d, s)
	if err != nil {
		return err
	}
	switch s.Kind {
	case "move":
		if err := d.Rename(from, to); err != nil {
			return err
		}
		return d.Symlink(s.To, from)
	case "unlink":
		return removeLink(d, from)
	case "relink":
		if err := removeLink(d, from); err != nil {
			return err
		}
		return d.Symlink(s.New, from)
	case "mkdir":
		return d.MkdirAll(to)
	case "write":
		return d.WriteFile(to, []byte(s.New), 0o600)
	}
	return fmt.Errorf("知らない手順です: %s", s.Kind)
}

func (s layoutStep) undo(ctx context.Context, d *disk.Dir) error {
	if s.Kind == "git-config" {
		_, err := program.Git().Output(ctx, s.To, "config", "core.hooksPath", s.Old)
		return err
	}
	from, to, err := stepNames(d, s)
	if err != nil {
		return err
	}
	switch s.Kind {
	case "move":
		if err := removeLink(d, from); err != nil {
			return err
		}
		return d.Rename(to, from)
	case "unlink":
		return d.Symlink(s.Old, from)
	case "relink":
		if err := removeLink(d, from); err != nil {
			return err
		}
		return d.Symlink(s.Old, from)
	case "mkdir":
		// What the server wrote there since stays, and so does the
		// directory, which then keeps the state in the lacia.
		if err := d.RemoveFile(to); err != nil {
			fmt.Printf("  %sは、空ではないので残しました。\n", s.To)
		}
		return nil
	case "write":
		if !s.Had {
			return d.Remove(to)
		}
		return d.WriteFile(to, []byte(s.Old), 0o600)
	}
	return fmt.Errorf("知らない手順です: %s", s.Kind)
}

func stepNames(d *disk.Dir, s layoutStep) (from, to string, err error) {
	if s.From != "" {
		if from, err = rel(d, s.From); err != nil {
			return "", "", err
		}
	}
	if s.To != "" {
		to, err = rel(d, s.To)
	}
	return from, to, err
}

// removeLink removes a link, and nothing else: a file or a directory at
// its place was put there by someone after the move.
func removeLink(d *disk.Dir, name string) error {
	info, err := d.Lstat(name)
	if err != nil {
		return err
	}
	if info.Mode()&fs.ModeSymlink == 0 {
		return fmt.Errorf("%sはリンクではないので、そのままにしました", filepath.Join(d.Path(), name))
	}
	return d.RemoveFile(name)
}

// repairWorktrees joins each repository with its worktrees at their new
// places, or, back, at the old ones. It returns how many worktrees are
// still not found afterwards, beyond those already missing before.
func repairWorktrees(ctx context.Context, repairs []layoutRepair, back bool) (int, error) {
	missing := 0
	for _, r := range repairs {
		main, paths := r.NewMain, r.NewPaths
		if back {
			main, paths = r.Main, r.Paths
		}
		var there []string
		for _, path := range paths {
			if pathExists(path) {
				there = append(there, path)
			}
		}
		if out, err := program.Git().Output(ctx, main, append([]string{"worktree", "repair"}, there...)...); err != nil {
			return missing, fmt.Errorf("%sで、git worktree repairに失敗しました: %w\n%s", main, err, out)
		}
		out, err := program.Git().Output(ctx, main, "worktree", "list", "--porcelain")
		if err != nil {
			return missing, err
		}
		if n := strings.Count(string(out), "\nprunable"); n > r.Missing {
			missing += n - r.Missing
		}
	}
	return missing, nil
}

// stopResidents stops what runs from the places that move, and reports
// whether the server was running, to start it again afterwards.
func stopResidents(ctx context.Context, j *layoutJournal) (bool, error) {
	if j.Notifier {
		fmt.Println("  通知アプリを止めます。")
		program.Launchctl().Output(ctx, "", "bootout", "gui/"+strconv.Itoa(os.Getuid())+"/"+notifierLabel())
	}
	if j.Agent {
		fmt.Println("  lacia agentを止めます。")
		if err := osPlatform.Service.Stop(ctx, agentService(), func() (func() error, error) { return func() error { return nil }, nil }); err != nil {
			return false, err
		}
	}
	if !j.Serve {
		return false, nil
	}
	fmt.Println("  サーバーを止めます。")
	return stopForUpdate(ctx, nil)
}

// startResidents starts again what stopResidents stopped. The server is
// registered again with the settings where they are now, which name its
// log and its file of settings.
func startResidents(ctx context.Context, j *layoutJournal, serving bool) error {
	if j.Serve {
		c, err := loadServeConfig(nil)
		if err != nil {
			return err
		}
		def, err := serveDefinition(c, filepath.Join(home.Dir(os.Getenv), installedBinary), serveLabel())
		if err != nil {
			return err
		}
		if _, err := osPlatform.Service.Register(ctx, def); err != nil {
			return err
		}
		if serving {
			fmt.Println("  サーバーを起動します。")
			if err := startServing(ctx, c); err != nil {
				return err
			}
		}
	}
	if j.Agent {
		fmt.Println("  lacia agentを起動します。")
		if err := osPlatform.Service.Start(ctx, agentService(), func() error { return nil }); err != nil {
			return err
		}
	}
	if j.Notifier {
		fmt.Println("  通知アプリを起動します。")
		plist := notifierAgent(j.Home)
		if out, err := program.Launchctl().Output(ctx, "", "bootstrap", "gui/"+strconv.Itoa(os.Getuid()), plist); err != nil {
			return fmt.Errorf("通知アプリを起動できませんでした。launchctl bootstrap gui/%d %sを実行してください: %w\n%s", os.Getuid(), plist, err, out)
		}
	}
	return nil
}

func writeLayoutSteps(out io.Writer, p *layoutPlan) {
	for i, s := range p.Steps {
		fmt.Fprintf(out, "  %d. %s\n", i+1, s.What)
	}
	if n := worktreeCount(p.Repairs); n > 0 {
		fmt.Fprintf(out, "  %d. %d個のリポジトリーで、作業ツリー%d個をgit worktree repairでつなぎ直します\n", len(p.Steps)+1, len(p.Repairs), n)
	}
}

func worktreeCount(repairs []layoutRepair) int {
	n := 0
	for _, r := range repairs {
		n += len(r.Paths)
	}
	return n
}
