package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/imos/lacia-system/internal/home"
)

// reportLayout is lacia layout migrate --check: what moves and how large
// it is, what stays, what stops, which worktrees are joined again, and
// what still names the old places. It reads, and changes nothing.
func reportLayout(ctx context.Context, out io.Writer, p *layoutPlan) error {
	fmt.Fprintln(out, "移す前の確認です。何も動かしていません。")
	fmt.Fprintf(out, "\n移すこと（%d件）\n", len(p.Steps)+min(len(p.Repairs), 1))
	writeLayoutSteps(out, p)
	old := oldPlaces(p)
	var links []string
	fmt.Fprintln(out, "\n動かすものの大きさ（同じディスクの中で名前を付け替えるので、大きさにかかわらず、すぐに終わります）")
	for _, s := range p.Steps {
		if s.Kind != "move" {
			continue
		}
		size, children := walkSizes(p.before(s.From), old, &links)
		fmt.Fprintf(out, "  %s: %s\n", p.before(s.From), sizeText(size))
		if local := children[filepath.Join(p.before(s.From), "local")]; len(local) > 0 {
			writeLargest(out, local)
		}
	}
	if len(p.kept) > 0 {
		fmt.Fprintln(out, "\nいまの場所のままにするもの")
		for _, k := range p.kept {
			fmt.Fprintln(out, "  "+k)
		}
	}
	fmt.Fprintln(out, "\n移すあいだ止める常駐")
	stops := 0
	for _, r := range []struct {
		on   bool
		what string
	}{{p.notifier, "通知アプリ（" + notifierLabel() + "）。止めているあいだは、Macへの通知、予約、ほかの端末からの依頼が届きません"}, {p.serve, "ログインのときに起動したサーバー（" + serveLabel() + "）"}, {p.agent, "lacia agent（" + agentService() + "）"}} {
		if r.on {
			fmt.Fprintln(out, "  "+r.what)
			stops++
		}
	}
	if stops == 0 {
		fmt.Fprintln(out, "  ありません")
	}
	fmt.Fprintln(out, "  動いている会話（CodexとClaude Code）は、移す前に閉じておきます。")
	if n := worktreeCount(p.Repairs); n > 0 {
		missing := 0
		fmt.Fprintf(out, "\nつなぎ直す作業ツリー（%d個のリポジトリーの%d個）\n", len(p.Repairs), n)
		for _, r := range p.Repairs {
			fmt.Fprintf(out, "  %s: %d個\n", r.Main, len(r.Paths))
			missing += r.Missing
		}
		if missing > 0 {
			fmt.Fprintf(out, "  ほかに、いまも見つからない作業ツリーが%d個あります。これはつなぎ直しません。\n", missing)
		}
	}
	fmt.Fprintf(out, "\n古い場所を絶対パスで指しているリンク（%d個）\n", len(links))
	fmt.Fprintln(out, "  移したあとも、古い場所に残すリンクを通して使えます。古い場所を消す前に直します。")
	for _, l := range links[:min(len(links), 10)] {
		fmt.Fprintln(out, "  "+l)
	}
	if len(links) > 10 {
		fmt.Fprintf(out, "  ほか%d個\n", len(links)-10)
	}
	fmt.Fprintln(out, "\n古い場所を書いているファイル（古い場所を消す前に直します）")
	found := false
	for _, f := range mentioningFiles(p.home, old) {
		fmt.Fprintln(out, "  "+f)
		found = true
	}
	if !found {
		fmt.Fprintln(out, "  見つかりませんでした")
	}
	return nil
}

// oldPlaces are the places that move or are left behind, as a file or a
// link may name them.
func oldPlaces(p *layoutPlan) []string {
	places := []string{home.Legacy(os.Getenv), notifierState(p.home)}
	for _, s := range p.Steps {
		if s.Kind == "move" {
			places = append(places, p.before(s.From))
		}
	}
	slices.Sort(places)
	return slices.Compact(places)
}

// walkSizes adds up the files under dir without following links, with the
// size of each entry of each directory, and adds to links each link whose
// target names an old place by absolute path.
func walkSizes(dir string, old []string, links *[]string) (int64, map[string]map[string]int64) {
	var total int64
	children := map[string]map[string]int64{}
	local := filepath.Join(dir, "local")
	filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if e.Type()&fs.ModeSymlink != 0 {
			if target, err := os.Readlink(path); err == nil && filepath.IsAbs(target) && slices.ContainsFunc(old, func(o string) bool { return target == o || within(o, target) }) {
				*links = append(*links, path+" → "+target)
			}
			return nil
		}
		info, err := e.Info()
		if err != nil || e.IsDir() {
			return nil
		}
		total += info.Size()
		if within(local, path) {
			top := strings.SplitN(strings.TrimPrefix(path, local+string(filepath.Separator)), string(filepath.Separator), 2)[0]
			if children[local] == nil {
				children[local] = map[string]int64{}
			}
			children[local][top] += info.Size()
		}
		return nil
	})
	return total, children
}

func writeLargest(out io.Writer, sizes map[string]int64) {
	names := slices.Collect(func(yield func(string) bool) {
		for name := range sizes {
			if !yield(name) {
				return
			}
		}
	})
	slices.SortFunc(names, func(a, b string) int { return cmp.Compare(sizes[b], sizes[a]) })
	fmt.Fprintln(out, "    そのうちlocal/の大きいもの:")
	for _, name := range names[:min(len(names), 10)] {
		fmt.Fprintf(out, "      %s: %s\n", name, sizeText(sizes[name]))
	}
}

func sizeText(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
}

// mentioningFiles are the files of the machine that start or set up what
// lacia runs, and name an old place, with the places they name.
func mentioningFiles(h string, old []string) []string {
	files := []string{".codex/config.toml", ".claude/settings.json", ".claude.json", ".zshrc", ".zprofile", ".bashrc", ".bash_profile", ".profile", ".config/fish/config.fish"}
	agents, _ := filepath.Glob(filepath.Join(h, "Library", "LaunchAgents", "*.plist"))
	units, _ := filepath.Glob(filepath.Join(h, ".config", "systemd", "user", "*.service"))
	var found []string
	for _, f := range append(append(prefixed(h, files), agents...), units...) {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		var names []string
		for _, o := range old {
			if strings.Contains(string(data), o) {
				names = append(names, o)
			}
		}
		if len(names) > 0 {
			found = append(found, f+"（"+strings.Join(names, "、")+"）")
		}
	}
	return found
}

func prefixed(dir string, names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = filepath.Join(dir, filepath.FromSlash(n))
	}
	return out
}
