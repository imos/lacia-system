package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/imos/lacia-system/internal/effect/program"
	"github.com/imos/lacia-system/internal/home"
)

// lacia layout migrate moves a machine set up before this version to the
// places of docs/design/settings.md: the lacia to ~/lacia, a mirror to
// ~/lacia-<name>, the clone of the source into local/git of the lacia, the
// settings to ~/.config/lacia, and the state and the logs, with those of
// the menu-bar app, to local/runtime of the lacia. Each move is a rename
// within the home, and leaves a link at the old place, so that what still
// names it keeps working until the owner removes it. Nothing is removed.

// layoutStep is one change of the move, as the journal keeps it, so that
// --undo can take it back.
type layoutStep struct {
	// Kind is move (From to To, with a link left at From), unlink (the
	// link From to Old), relink (the link From from Old to New), mkdir (To),
	// write (the file To from Old, which was there when Had, to New), or
	// git-config (core.hooksPath of the repository To, from Old to New).
	Kind string `json:"kind"`
	What string `json:"what"`
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
	Old  string `json:"old,omitempty"`
	New  string `json:"new,omitempty"`
	Had  bool   `json:"had,omitempty"`
}

// layoutRepair is a repository whose worktrees are joined again after the
// move: git worktree repair in the main worktree, with the new place of
// each linked one.
type layoutRepair struct {
	Main     string   `json:"main"`
	NewMain  string   `json:"new_main"`
	Paths    []string `json:"paths"`
	NewPaths []string `json:"new_paths"`
	// Missing are the worktrees already gone before the move.
	Missing int `json:"missing"`
}

type layoutPlan struct {
	home    string
	Steps   []layoutStep   `json:"steps"`
	Repairs []layoutRepair `json:"repairs"`
	// kept are what stays where it is, with why.
	kept []string
	// root is the lacia of the machine, and newRoot where it goes.
	root, newRoot string
	// notifier, serve and agent are the residents to stop while moving.
	notifier, serve, agent bool
}

// notifierLabel is the launchd agent of the menu-bar app (manage.py), or
// one of the name LACIA_LABEL gives, as for a trial.
func notifierLabel() string {
	if label := os.Getenv("LACIA_LABEL"); label != "" {
		return label + ".notifications"
	}
	return "jp.imoz.lacia.notifications"
}

// planLayout reads the machine and plans the move. It changes nothing.
func planLayout(ctx context.Context, getenv func(string) string) (*layoutPlan, error) {
	switch {
	case layoutRefused != "":
		return nil, errors.New(layoutRefused)
	case getenv("LACIA_HOME") != "" || getenv("LACIA_CONFIG") != "":
		return nil, errors.New("環境変数LACIA_HOMEかLACIA_CONFIGで置き場所を決めている端末（Podなど）は、その設定を書いた側で移します")
	}
	h, err := filepath.EvalSymlinks(home.User(getenv))
	if err != nil {
		return nil, err
	}
	// Every place is named from the home as it really is, so that paths
	// compare as they are written by Git and in links.
	given := getenv
	getenv = func(name string) string {
		if name == "HOME" || name == "USERPROFILE" {
			return h
		}
		return given(name)
	}
	path := home.Settings(getenv).Path()
	text, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("端末の設定（%s）を読めませんでした。lacia setupで入れた端末で実行してください: %w", path, err)
	}
	profiles := home.Profiles(path)
	root := profiles[""]["root"]
	if root == "" && profiles[""]["default"] != "" {
		root = profiles[profiles[""]["default"]]["root"]
	}
	if root == "" {
		return nil, fmt.Errorf("端末の設定（%s）に、レイシアの場所（root）がありません", path)
	}
	p := &layoutPlan{home: h}
	if p.root, err = filepath.EvalSymlinks(resolvePath("", root)); err != nil {
		return nil, fmt.Errorf("端末の設定に書いたレイシア（%s）が見つかりません。移した場合は、新しい場所でlacia hereを実行してください: %w", root, err)
	}
	p.newRoot = p.placeLacia(p.root, filepath.Join(h, "lacia"), "記録")
	var mirrors []string
	for _, l := range home.Lacias(getenv, path) {
		real, err := filepath.EvalSymlinks(l.Root)
		if err != nil || real == p.root || !l.Mirror {
			if err == nil && real != p.root && !slices.Contains(mirrors, real) {
				p.kept = append(p.kept, fmt.Sprintf("プロファイル%sのレイシア（%s）は、読むためだけのレイシアではないので、いまの場所のままにします。", l.Name, l.Root))
			}
			continue
		}
		mirrors = append(mirrors, p.placeLacia(real, filepath.Join(h, "lacia-"+l.Name), "読むためだけのレイシア（"+l.Label+"）"))
	}
	source, err := p.placeSource(ctx, getenv)
	if err != nil {
		return nil, err
	}
	config, err := p.placeSettings(getenv, path, string(text), source)
	if err != nil {
		return nil, err
	}
	runtimeDir := filepath.Join(p.newRoot, "local", "runtime")
	if _, err := os.Lstat(filepath.Join(p.root, "local", "runtime")); err != nil {
		p.Steps = append(p.Steps, layoutStep{Kind: "mkdir", To: runtimeDir, What: "レイシアの中に、状態とログの置き場所を作ります"})
	}
	legacy := home.Legacy(getenv)
	for _, name := range []string{"state", "logs"} {
		p.placeDir(filepath.Join(legacy, name), filepath.Join(runtimeDir, name), "サーバーの"+map[string]string{"state": "状態", "logs": "ログ"}[name])
	}
	if err := p.placeNotifier(config); err != nil {
		return nil, err
	}
	if err := p.planGit(ctx, append([]string{p.root}, mirrors...), source); err != nil {
		return nil, err
	}
	p.planResidents(ctx)
	return p, nil
}

// placeLacia moves the lacia at from to its place, unless it is there, or
// the place is taken by something else, and returns where it will be.
func (p *layoutPlan) placeLacia(from, to, what string) string {
	if from == to {
		return from
	}
	if info, err := os.Lstat(to); err == nil {
		target, _ := os.Readlink(to)
		resolved, linkErr := filepath.EvalSymlinks(to)
		if info.Mode()&fs.ModeSymlink == 0 || linkErr == nil && resolved != from {
			p.kept = append(p.kept, fmt.Sprintf("%sは、%sにほかのものがあるので、いまの場所（%s）のままにします。", what, to, from))
			return from
		}
		// A link that leads nowhere, or to the lacia itself, gives way.
		p.Steps = append(p.Steps, layoutStep{Kind: "unlink", From: to, Old: target, What: fmt.Sprintf("%sのリンク（行き先は%s）を外します", to, target)})
	}
	return p.placeDir(from, to, what)
}

// placeDir moves a directory that is there to a place that is free, and
// returns where it will be.
func (p *layoutPlan) placeDir(from, to, what string) string {
	from = p.moved(from)
	info, err := os.Lstat(p.before(from))
	switch {
	case err != nil:
		return from
	case info.Mode()&fs.ModeSymlink != 0 && p.resolves(from, to):
		// Left behind by a move before.
		return to
	case !info.IsDir():
		p.kept = append(p.kept, fmt.Sprintf("%s（%s）は、ディレクトリーではないので、そのままにします。", what, from))
		return from
	case !within(p.home, from) || !within(p.home, to):
		p.kept = append(p.kept, fmt.Sprintf("%s（%s）は、ホームの外にあるので、いまの場所のままにします。", what, from))
		return from
	}
	if _, err := os.Lstat(p.before(to)); err == nil && !p.freed(to) {
		p.kept = append(p.kept, fmt.Sprintf("%sは、移す先（%s）にすでに何かあるので、いまの場所（%s）のままにします。", what, to, from))
		return from
	}
	p.Steps = append(p.Steps, layoutStep{Kind: "move", From: from, To: to, What: fmt.Sprintf("%sを、%sから%sへ移し、古い場所にリンクを残します", what, from, to)})
	return to
}

func (p *layoutPlan) resolves(link, to string) bool {
	real, err := filepath.EvalSymlinks(p.before(link))
	return err == nil && real == to
}

// freed reports whether a step before frees the place.
func (p *layoutPlan) freed(path string) bool {
	for _, s := range p.Steps {
		if (s.Kind == "unlink" || s.Kind == "move") && s.From == path {
			return true
		}
	}
	return false
}

// moved is where path will be after the moves planned so far.
func (p *layoutPlan) moved(path string) string {
	for _, s := range p.Steps {
		if s.Kind == "move" {
			path = rebase(path, s.From, s.To)
		}
	}
	return path
}

// before is where path, as it will be named after the moves planned so far,
// is now.
func (p *layoutPlan) before(path string) string {
	for _, s := range slices.Backward(p.Steps) {
		if s.Kind == "move" {
			path = rebase(path, s.To, s.From)
		}
	}
	return path
}

// rebase puts path, if it lies in from, in to instead.
func rebase(path, from, to string) string {
	if path == from {
		return to
	}
	if rest, ok := strings.CutPrefix(path, from+string(filepath.Separator)); ok {
		return filepath.Join(to, rest)
	}
	return path
}

func within(dir, path string) bool {
	return path != dir && strings.HasPrefix(path, dir+string(filepath.Separator))
}

// remoteRepo takes host/org/repo out of the URL of a remote.
var remoteRepo = regexp.MustCompile(`^(?:[a-z+]+://)?(?:[^@/]+@)?([^/:]+)[:/]+(?:\d+/)?(.+?)(?:\.git)?/?$`)

// placeSource moves the clone of the source (the source of the settings,
// or ~/.lacia/src) into local/git of the lacia, and returns where it will
// be, or "" when there is none.
func (p *layoutPlan) placeSource(ctx context.Context, getenv func(string) string) (string, error) {
	src, err := machineSetting("source")
	if err != nil {
		return "", err
	}
	link := filepath.Join(home.Legacy(getenv), "src")
	if src == "" {
		src = link
	}
	real, err := filepath.EvalSymlinks(src)
	if err != nil || !pathExists(filepath.Join(real, ".git")) {
		return "", nil
	}
	name := "lacia-system"
	if out, err := program.Git().Output(ctx, real, "remote", "get-url", "origin"); err == nil {
		if m := remoteRepo.FindStringSubmatch(strings.TrimSpace(string(out))); m != nil {
			name = filepath.Join(m[1], filepath.FromSlash(m[2]))
		}
	}
	to := filepath.Join(p.newRoot, "local", "git", name)
	if p.moved(real) == to {
		return to, nil
	}
	placed := p.placeDir(real, to, "本体のクローン")
	if target, err := os.Readlink(link); err == nil && placed == to && p.moved(real) == to && link != real {
		p.Steps = append(p.Steps, layoutStep{Kind: "relink", From: link, Old: target, New: to, What: fmt.Sprintf("%sのリンクの行き先を、%sにします", link, to)})
	}
	return placed, nil
}

// placeSettings moves ~/.lacia/config to ~/.config/lacia, and writes the
// new places of the lacias and of the source in the settings. It returns
// the directory of the settings after the move.
func (p *layoutPlan) placeSettings(getenv func(string) string, path, text, source string) (string, error) {
	user, legacy := home.UserConfig(getenv), filepath.Join(home.Legacy(getenv), "config")
	if info, err := os.Lstat(user); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		target, _ := os.Readlink(user)
		if resolved, err := filepath.EvalSymlinks(user); err == nil && resolved != legacy {
			return "", fmt.Errorf("%sが、%sへのリンクです。どちらに置くかを決めて、リンクを外してから実行してください", user, resolved)
		}
		p.Steps = append(p.Steps, layoutStep{Kind: "unlink", From: user, Old: target, What: fmt.Sprintf("%sのリンク（行き先は%s）を外します", user, target)})
	}
	if info, err := os.Lstat(legacy); err == nil && info.IsDir() {
		if _, err := os.Lstat(user); err != nil || p.freed(user) {
			p.placeDir(legacy, user, "端末の設定とログインの一覧")
		} else {
			entries, err := os.ReadDir(legacy)
			if err != nil {
				return "", err
			}
			for _, e := range entries {
				p.placeDir(filepath.Join(legacy, e.Name()), filepath.Join(user, e.Name()), "端末の設定の"+e.Name())
			}
		}
	}
	file := p.moved(path)
	updated := p.settingsText(text, source)
	if updated != text {
		p.Steps = append(p.Steps, layoutStep{Kind: "write", To: file, Old: text, New: updated, Had: true, What: fmt.Sprintf("端末の設定（%s）に、移した先の場所を書きます", file)})
	}
	return filepath.Dir(file), nil
}

// settingsText is the file of the machine with the roots that move written
// at their new places, and the source at its place.
func (p *layoutPlan) settingsText(text, source string) string {
	lines := strings.SplitAfter(text, "\n")
	roots, _ := rootLines(lines)
	for _, r := range roots {
		real, err := filepath.EvalSymlinks(r.root)
		if err != nil {
			continue
		}
		if to := p.moved(real); to != real {
			lines[r.index] = "root = " + settingPath(to) + "\n"
		}
	}
	text = strings.Join(lines, "")
	if source == "" {
		return text
	}
	line := "source = " + settingPath(source)
	if m := regexp.MustCompile(`(?m)^source[ \t]*=.*$`).FindStringIndex(text); m != nil {
		return text[:m[0]] + line + text[m[1]:]
	}
	return appendMachineSetting(text, line)
}

// notifierState is the directory of the settings and the state of the
// menu-bar app before the move.
func notifierState(h string) string {
	return filepath.Join(h, "Library", "Application Support", "Lacia Notifications")
}

// placeNotifier moves the state of the menu-bar app, with its config.json,
// to local/runtime/agent of the lacia whose copy it keeps, and writes the
// new place of that lacia in its settings. The old place stays a link,
// through which manage.py and the launchd agent keep finding the files.
// The app of a machine that serves its own records keeps no lacia in its
// settings, and stays where it is.
func (p *layoutPlan) placeNotifier(config string) error {
	dir := notifierState(p.home)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil
	}
	// The app reads ~/.config/lacia/notifier.json first, when the owner
	// put one there.
	file, name := filepath.Join(config, "notifier.json"), ""
	data, err := os.ReadFile(p.before(file))
	if err != nil {
		name = "config.json"
		if data, err = os.ReadFile(filepath.Join(dir, name)); err != nil {
			return nil
		}
	}
	var settings map[string]any
	if err := json.Unmarshal(data, &settings); err != nil {
		return fmt.Errorf("通知アプリの設定を読めませんでした: %w", err)
	}
	repo, _ := settings["tasks_repo"].(string)
	if repo == "" {
		p.kept = append(p.kept, fmt.Sprintf("通知アプリの設定と状態（%s）は、この端末のサーバーにつなぐ形なので、いまの場所のままにします。", dir))
		return nil
	}
	real, err := filepath.EvalSymlinks(repo)
	if err != nil {
		return fmt.Errorf("通知アプリの設定のtasks_repo（%s）が見つかりません: %w", repo, err)
	}
	newRepo := p.moved(real)
	state := p.placeDir(dir, filepath.Join(newRepo, "local", "runtime", "agent"), "通知アプリの状態と設定")
	if name != "" {
		file = filepath.Join(state, name)
	}
	if newRepo == real {
		return nil
	}
	settings["tasks_repo"] = newRepo
	updated, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	p.Steps = append(p.Steps, layoutStep{Kind: "write", To: file, Old: string(data), Had: true, New: string(updated) + "\n", What: fmt.Sprintf("通知アプリの設定（%s）で、記録のコピーの場所を%sにします", file, newRepo)})
	return nil
}

// planGit plans what the Git of the moved repositories needs: the hooks
// of the lacias, written by absolute path, and the links between each
// repository and its worktrees, which name each other by absolute path.
func (p *layoutPlan) planGit(ctx context.Context, lacias []string, source string) error {
	for i, dir := range lacias {
		// The lacias are named where they will be; Git reads them where
		// they are.
		dir = p.before(dir)
		lacias[i] = dir
		out, err := program.Git().Output(ctx, dir, "config", "--get", "core.hooksPath")
		hooks := strings.TrimSpace(string(out))
		if err != nil || !filepath.IsAbs(hooks) {
			continue
		}
		if moved := p.moved(hooks); moved != hooks {
			p.Steps = append(p.Steps, layoutStep{Kind: "git-config", To: p.moved(dir), Old: hooks, New: moved, What: fmt.Sprintf("%sのフックの場所を、%sにします", p.moved(dir), moved)})
		}
	}
	repos := map[string]bool{}
	for _, dir := range lacias {
		repos[filepath.Join(dir, ".git")] = true
		findRepos(filepath.Join(dir, "local"), 5, repos)
	}
	if source != "" {
		repos[filepath.Join(p.before(source), ".git")] = true
	}
	for _, common := range slices.Sorted(maps.Keys(repos)) {
		r, err := p.repair(ctx, common)
		if err != nil {
			return err
		}
		if r != nil {
			p.Repairs = append(p.Repairs, *r)
		}
	}
	return nil
}

// findRepos adds the Git directory of each repository and worktree it
// finds within depth levels of dir. It does not go into one.
func findRepos(dir string, depth int, repos map[string]bool) {
	entries, err := os.ReadDir(dir)
	if err != nil || depth == 0 {
		return
	}
	for _, e := range entries {
		if e.Name() != ".git" {
			continue
		}
		if e.IsDir() {
			repos[filepath.Join(dir, ".git")] = true
		} else if data, err := os.ReadFile(filepath.Join(dir, ".git")); err == nil {
			gitdir := strings.TrimSpace(strings.TrimPrefix(string(data), "gitdir:"))
			if common, _, ok := strings.Cut(gitdir, string(filepath.Separator)+"worktrees"+string(filepath.Separator)); ok && filepath.IsAbs(common) {
				repos[common] = true
			}
		}
		return
	}
	for _, e := range entries {
		if e.IsDir() && e.Type()&fs.ModeSymlink == 0 {
			findRepos(filepath.Join(dir, e.Name()), depth-1, repos)
		}
	}
}

// repair plans joining the worktrees of the repository whose Git directory
// is common, or nil when neither it nor any of its worktrees moves.
func (p *layoutPlan) repair(ctx context.Context, common string) (*layoutRepair, error) {
	if !pathExists(common) {
		return nil, nil
	}
	out, err := program.Git().Output(ctx, "", "--git-dir="+common, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, nil
	}
	var r layoutRepair
	moves := false
	for i, block := range strings.Split(strings.TrimSpace(string(out)), "\n\n") {
		path, bare, prunable := "", false, false
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "worktree "):
				path = strings.TrimPrefix(line, "worktree ")
			case line == "bare":
				bare = true
			case strings.HasPrefix(line, "prunable"):
				prunable = true
			}
		}
		if real, err := filepath.EvalSymlinks(path); err == nil {
			path = real
		}
		switch {
		case i == 0 && bare:
			return nil, nil
		case i == 0:
			r.Main, r.NewMain = path, p.moved(path)
			moves = r.Main != r.NewMain
		case prunable || !pathExists(path):
			r.Missing++
		default:
			r.Paths, r.NewPaths = append(r.Paths, path), append(r.NewPaths, p.moved(path))
			moves = moves || p.moved(path) != path
		}
	}
	// A repository without worktrees carries its own Git directory along,
	// and has nothing to join.
	if !moves || r.Main == "" || len(r.Paths) == 0 {
		return nil, nil
	}
	return &r, nil
}

// planResidents finds what runs from the places that move: the menu-bar
// app, and the server and lacia agent that lacia setup registered.
func (p *layoutPlan) planResidents(ctx context.Context) {
	if len(p.Steps) == 0 {
		return
	}
	p.notifier = notifierAgent(p.home) != "" && fileExists(notifierAgent(p.home))
	if st, err := osPlatform.Service.Status(ctx, serveLabel()); err == nil && st.Defined && !st.Foreign {
		p.serve = true
	}
	if label := agentService(); label != "" {
		if st, err := osPlatform.Service.Status(ctx, label); err == nil && st.Defined && !st.Foreign {
			p.agent = true
		}
	}
}

// oldLayoutHint tells, on a machine set up before this version, that
// lacia layout migrate brings it to the new places, or "" on one already
// there, or whose places LACIA_HOME or LACIA_CONFIG decide.
func oldLayoutHint(getenv func(string) string) string {
	if layoutRefused != "" || getenv("LACIA_HOME") != "" || getenv("LACIA_CONFIG") != "" {
		return ""
	}
	legacy := home.Legacy(getenv)
	for _, name := range []string{"config", "state", "logs"} {
		if info, err := os.Lstat(filepath.Join(legacy, name)); err == nil && info.IsDir() {
			return "この端末は、以前のバージョンの置き場所（" + legacy + "）を使っています。いまのままでも動きます。lacia layout migrate --checkで移すものを確かめてから、lacia layout migrateで新しい置き場所へ移せます。"
		}
	}
	return ""
}
