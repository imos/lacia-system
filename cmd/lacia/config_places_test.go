package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/task"
)

// The file of the machine may describe several Lacias as profiles, each
// with its records, its clone of the source and whether it is a copy only
// to read; a command run without --profile uses LACIA_PROFILE, when the file
// has it, or else the default.
func TestMachineProfiles(t *testing.T) {
	dir, root := homeEnv(t)
	t.Chdir(dir)
	family := filepath.Join(dir, "family")
	settings := writeFile(t, filepath.Join(dir, ".lacia", "config", "lacia.conf"),
		"default = work\n[work]\nroot = "+root+"\nsource = ~/src\n[family]\nroot = "+family+"\nmirror = true\n")
	if got, err := machineRoot(); err != nil || got != root {
		t.Fatalf("root of the default: %q %v", got, err)
	}
	if _, err := sourceDir(); err == nil || !strings.Contains(err.Error(), filepath.Join(dir, "src")) {
		t.Fatalf("a missing source: %v", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := cloneSource(); got != filepath.Join(dir, "src") {
		t.Fatalf("source: %q", got)
	}
	c, err := loadServeConfig([]string{"--root", root})
	if err != nil {
		t.Fatal(err)
	}
	if *c.str("profile") != "work" || c.origin["profile"] != "端末の設定のdefault" || *c.on("mirror") {
		t.Fatalf("profile=%q origin=%q mirror=%v", *c.str("profile"), c.origin["profile"], *c.on("mirror"))
	}
	text := placesText(*c.str("config"), c.origin["config"], *c.str("profile"), c.origin["profile"])
	for _, want := range []string{settings + "（これまでの場所）", "プロファイル: work（端末の設定のdefault）", filepath.Join(dir, ".config", "lacia", "secrets", "work") + "、なければ", "本体のソース: " + filepath.Join(dir, "src")} {
		if !strings.Contains(text, want) {
			t.Errorf("places lack %q:\n%s", want, text)
		}
	}

	// LACIA_PROFILE wins when the file has it; a server without profiles
	// names itself local, which the file lacks.
	t.Setenv("LACIA_PROFILE", "family")
	if got, err := machineRoot(); err != nil || got != family {
		t.Fatalf("root of LACIA_PROFILE: %q %v", got, err)
	}
	if c, err := loadServeConfig([]string{"--root", root}); err != nil || !*c.on("mirror") || c.origin["profile"] != "環境変数LACIA_PROFILE" {
		t.Fatalf("mirror of family: %v", err)
	}
	if got := cloneSource(); got != "" {
		t.Fatalf("the family has no source of its own, and ~/.lacia/src is missing: %q", got)
	}
	t.Setenv("LACIA_PROFILE", "local")
	if got, _ := machineRoot(); got != root {
		t.Fatalf("an unknown LACIA_PROFILE: %q", got)
	}

	// default belongs to the common part, and names a profile of the file.
	writeFile(t, settings, "[work]\ndefault = work\n")
	if _, err := machineRoot(); err == nil || !strings.Contains(err.Error(), "共通の部分") {
		t.Fatalf("default in a profile: %v", err)
	}
	writeFile(t, settings, "default = home\n[work]\n")
	if _, err := loadServeConfig([]string{"--root", root}); err == nil || !strings.Contains(err.Error(), "home") {
		t.Fatalf("default without its profile: %v", err)
	}
}

// Without DISCORD_BOT_TOKEN or DISCORD_BOT_TOKEN_FILE, the bot reads the
// secret discord-token of its profile.
func TestDiscordTokenSecret(t *testing.T) {
	dir, _ := homeEnv(t)
	for name, value := range map[string]string{"DISCORD_BOT_TOKEN": "", "DISCORD_BOT_TOKEN_FILE": "", "DISCORD_GUILD_ID": "1", "DISCORD_CHANNEL_IDS": "2", "LACIA_DISCORD_AUTHOR_IDS": "3", "LACIA_DISCORD_AUTHOR_POLICY": ""} {
		t.Setenv(name, value)
	}
	state, err := disk.OpenTools(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	if _, err := newDiscord(state, "discord.json", "home", members{}, nil, task.JST); err == nil {
		t.Fatal("started without a token")
	}
	writeFile(t, filepath.Join(dir, ".config", "lacia", "secrets", "home", "discord-token"), "token\n")
	if _, err := newDiscord(state, "discord.json", "home", members{}, nil, task.JST); err != nil {
		t.Fatalf("the secret of the profile: %v", err)
	}
	if _, err := newDiscord(state, "discord.json", "work", members{}, nil, task.JST); err == nil {
		t.Fatal("read the secret of another profile")
	}
}
