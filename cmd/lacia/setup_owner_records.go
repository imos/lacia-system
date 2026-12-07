package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/task"
)

// calendarsFile is the list of calendars lacia serve reads when the settings
// name no other.
const calendarsFile = ".lacia/calendars.json"

// profileName is the line of memory/profile.md that carries the name, as
// the first content leaves it.
const profileName = "- 呼び名："

// setOwner writes what lacia setup was told about the owner into the
// records: on records that were there before, the name to call her by, and
// on any records, the account whose calendar is read. It changes nothing
// else.
func setOwner(root string, o *setupOptions, fresh bool) error {
	rename := !fresh && o.name != ""
	if !rename && o.calendar == "" {
		return nil
	}
	if readOnlyCopy(root) {
		return errors.New("ここは記録の読み取り専用のコピーです。lacia serveが記録を書き込む端末で、lacia setupを実行してください")
	}
	if err := requireCurrentRecords(root); err != nil {
		return err
	}
	records, err := disk.OpenRecords(root)
	if err != nil {
		return err
	}
	defer records.Close()
	if rename {
		if err := askName(o, nil); err != nil {
			return err
		}
		if err := writeOwnerName(records, o.name); err != nil {
			return err
		}
	}
	return writeCalendars(records, o.calendar)
}

// writeOwnerName puts the name into the settings of the records, and into
// the profile when its line is still empty: the rest of the profile is the
// owner's and Lacia's to write.
func writeOwnerName(records *disk.Dir, name string) error {
	settings := map[string]json.RawMessage{}
	if data, err := records.ReadFile(task.ConfigFile); err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			return fmt.Errorf("%sを読めません: %w", task.ConfigFile, err)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	current := ""
	json.Unmarshal(settings["user"], &current)
	if name == current {
		fmt.Printf("呼び名は「%s」のままです。\n", name)
		return nil
	}
	settings["user"], _ = json.Marshal(name)
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	if err := records.WriteFileNoSync(task.ConfigFile, append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("%sのuserを「%s」にしました。\n", task.ConfigFile, name)
	profile := filepath.Join("memory", "profile.md")
	data, err = records.ReadFile(profile)
	if err != nil {
		return nil
	}
	lines := strings.Split(string(data), "\n")
	for i, line := range lines {
		if strings.TrimSpace(line) == profileName {
			lines[i] = profileName + name
			if err := records.WriteFileNoSync(profile, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
				return err
			}
			fmt.Println("memory/profile.mdに呼び名を書きました。")
			break
		}
	}
	return nil
}

// checkCalendarAccount refuses what is not an address before setup starts.
func checkCalendarAccount(account string) error {
	at := strings.Index(account, "@")
	if account != "" && (at < 1 || at == len(account)-1 || strings.ContainsAny(account, " \t\r\n\"\\<>")) {
		return errors.New("--calendarには、予定を読むGoogleアカウントのメールアドレスを書いてください（例: tanaka@example.com）")
	}
	return nil
}

// writeCalendars writes the list of calendars with the primary calendar of
// one account. A list that is already there is the owner's, and is left
// alone.
func writeCalendars(records *disk.Dir, account string) error {
	if account == "" {
		return nil
	}
	if fileExists(filepath.Join(records.Path(), calendarsFile)) {
		return fmt.Errorf("%sが、すでにあります。読むカレンダーを変えるときは、このファイルを直してください", calendarsFile)
	}
	data, err := json.MarshalIndent([]map[string]string{{"account": account, "calendar_id": "primary", "label": "予定"}}, "", "  ")
	if err != nil {
		return err
	}
	if err := records.WriteFileNoSync(calendarsFile, append(data, '\n'), 0o644); err != nil {
		return err
	}
	fmt.Printf("%sに、%sの予定を読む設定を書きました。lacia restart --when-idleでサーバーが設定を読み直したら、ホームの画面の「予定の連携」で、Googleアカウントとの連携を許可してください。\n", calendarsFile, account)
	return nil
}
