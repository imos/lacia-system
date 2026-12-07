package home

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPlaces(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"HOME": dir}
	getenv := func(k string) string { return env[k] }
	write := func(path string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	user, tools := filepath.Join(dir, ".config", "lacia"), filepath.Join(dir, ".lacia", "config")
	// A new machine keeps its tools beside the versions, and writes its
	// settings in the new place.
	logins, settings := Logins(getenv), Settings(getenv)
	if logins.Path() != filepath.Join(user, "logins.json") || settings.Path() != filepath.Join(user, "lacia.conf") || Dir(getenv) != Versions(getenv) {
		t.Fatalf("a fresh machine: %+v %+v", logins, settings)
	}

	// A machine set up before keeps ~/.lacia, and writes a new file there.
	if err := os.MkdirAll(filepath.Dir(tools), 0o700); err != nil {
		t.Fatal(err)
	}
	logins, settings = Logins(getenv), Settings(getenv)
	if logins.Path() != filepath.Join(tools, "logins.json") || settings.Path() != filepath.Join(tools, "lacia.conf") || Dir(getenv) != filepath.Dir(tools) {
		t.Fatalf("a machine set up before: %+v %+v", logins, settings)
	}

	// The list of logins in ~/.config/lacia is in the new place already.
	write(filepath.Join(user, "logins.json"))
	if Logins(getenv).Path() != filepath.Join(user, "logins.json") {
		t.Fatalf("logins: %+v", Logins(getenv))
	}

	// The place so far, ~/.lacia/config.
	write(filepath.Join(tools, "lacia.conf"))
	if got := Settings(getenv); got.Path() != got.Tools || got.Place(got.Path()) != "これまでの場所" {
		t.Errorf("the place so far: %+v", got)
	}

	// The new place, ~/.config/lacia, is read first.
	write(filepath.Join(user, "lacia.conf"))
	if got := Settings(getenv); got.Path() != got.User || got.Place(got.Path()) != "新しい場所" || got.Place("/etc/lacia.conf") != "指定された場所" {
		t.Errorf("the new place: %+v", got)
	}

	// A secret is looked for in the directory of the profile, then in the
	// common one; XDG_CONFIG_HOME moves both with the settings.
	if Secret(getenv, "home", "discord-token") != "" {
		t.Error("a secret that is nowhere was found")
	}
	write(filepath.Join(user, "secrets", "discord-token"))
	if Secret(getenv, "home", "discord-token") != filepath.Join(user, "secrets", "discord-token") || Secret(getenv, "", "discord-token") != filepath.Join(user, "secrets", "discord-token") {
		t.Error("the common secret")
	}
	write(filepath.Join(user, "secrets", "home", "discord-token"))
	if Secret(getenv, "home", "discord-token") != filepath.Join(user, "secrets", "home", "discord-token") || Secret(getenv, "work", "discord-token") != filepath.Join(user, "secrets", "discord-token") {
		t.Error("the secret of the profile")
	}
	env["XDG_CONFIG_HOME"] = filepath.Join(dir, "xdg")
	if Settings(getenv).User != filepath.Join(dir, "xdg", "lacia", "lacia.conf") || Secret(getenv, "home", "discord-token") != "" {
		t.Errorf("XDG_CONFIG_HOME: %+v", Settings(getenv))
	}
	env["XDG_CONFIG_HOME"] = ""

	// LACIA_CONFIG_DIR and LACIA_HOME name the places themselves.
	env["LACIA_CONFIG_DIR"], env["LACIA_HOME"] = "/etc/lacia", "/opt/lacia"
	if Logins(getenv).Path() != filepath.Join("/etc/lacia", "logins.json") || Runtime(getenv, "") != "/opt/lacia" || Settings(getenv).Tools != filepath.Join("/opt/lacia", "config", "lacia.conf") {
		t.Errorf("named: %s %s", Logins(getenv).Path(), Runtime(getenv, ""))
	}
}
