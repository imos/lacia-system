package main

import (
	"errors"
	"fmt"

	"github.com/imos/lacia-system/internal/deploying"
)

const deployingUsage = `使い方:
  lacia deploying start <反映先> --task ID [--for 30m]
  lacia deploying done <反映先>
  lacia deploying list

サーバーへ新しい実行ファイルを入れる前に、startで「反映中」の印を付けます。
反映先には、記録の手順書で決めているサーバーの名前を、空白やスラッシュを入れずに書きます。
ほかの会話が印を付けているあいだは、startが断り、だれがどのタスクでいつまで反映しているかを表示します。
終わったらdoneで外します。--forを省くと30分で、長くても2時間で外れます。
いまの印は、lacia whoとlacia deploying listで見られます。`

func runDeploying(args []string) error {
	if len(args) == 0 {
		return errors.New(deployingUsage)
	}
	if apiBase() == "" {
		return errors.New(apiAddressHelp)
	}
	switch args[0] {
	case "list":
		printDeploying()
		return nil
	case "start", "done":
	default:
		return errors.New(deployingUsage)
	}
	fs := commandFlags("deploying " + args[0])
	taskID := fs.String("task", "", "反映するタスクのID（startのとき）")
	span := fs.Duration("for", deploying.DefaultFor, "印を付けておく長さ（startのとき）")
	if len(args) < 2 {
		return errors.New(deployingUsage)
	}
	target := args[1]
	if err := fs.Parse(args[2:]); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return errors.New(deployingUsage)
	}
	if args[0] == "start" {
		if *taskID == "" {
			return errors.New("startには、--taskで反映するタスクを指定してください")
		}
		var m deploying.Mark
		if err := apiCall("POST", "/api/deploying", map[string]any{"action": "start", "target": target, "task": *taskID, "minutes": int(span.Minutes())}, &m); err != nil {
			return err
		}
		fmt.Printf("%sに、反映中の印を付けました（%sまで）。終わったら、lacia deploying done %sで外してください。\n", m.Target, m.Until.In(commandLocation()).Format("15:04"), m.Target)
		return nil
	}
	var out struct {
		Mark    deploying.Mark
		Removed bool
	}
	if err := apiCall("POST", "/api/deploying", map[string]any{"action": "done", "target": target}, &out); err != nil {
		return err
	}
	if out.Removed {
		fmt.Printf("%sの反映中の印を外しました。\n", target)
	} else {
		fmt.Printf("%sには、反映中の印は付いていませんでした。\n", target)
	}
	return nil
}

func printDeploying() {
	var marks []deploying.Mark
	if err := apiCall("GET", "/api/deploying", nil, &marks); err != nil {
		fmt.Printf("\n反映中の印を読めませんでした（%v）。\n", err)
		return
	}
	fmt.Println("\nサーバーへの反映中の印:")
	if len(marks) == 0 {
		fmt.Println("  ありません。")
		return
	}
	for _, m := range marks {
		fmt.Printf("  %s  %s（%s）  %sから%sまで\n", m.Target, m.By, m.Task, m.Since.In(commandLocation()).Format("15:04"), m.Until.In(commandLocation()).Format("15:04"))
	}
}
