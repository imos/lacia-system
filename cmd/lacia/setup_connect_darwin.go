package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/imos/lacia-system/internal/effect/disk"
	"github.com/imos/lacia-system/internal/effect/program"
	"github.com/imos/lacia-system/internal/home"
	"github.com/imos/lacia-system/internal/schedule"
)

var connectDeviceID = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

func runSetupConnect(args []string) error {
	fs := commandFlags("setup --connect")
	kubeContext := fs.String("context", "docker-desktop", "接続先のkubectlのcontext")
	namespace := fs.String("namespace", "lacia", "接続先の名前空間")
	target := fs.String("target", "service/lacia", "ポート転送で接続するService")
	port := fs.Int("port", 18190, "Macで接続に使うポート")
	remotePort := fs.Int("remote-port", 80, "Serviceのポート")
	repo := fs.String("tasks-repo", "", "記録の読み取り専用のコピー")
	place := fs.String("place", "", "サーバーのplacesに登録してある場所の名前")
	device := fs.String("schedule-device", "", "サーバーに登録してある端末ID")
	secret := fs.String("schedule-secret-file", "", "登録済みの端末とサーバーが共有する秘密のファイル")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 || *kubeContext == "" || *namespace == "" || *target == "" ||
		*repo == "" || *place == "" || *device == "" || *secret == "" ||
		*port < 1 || *port > 65535 || *remotePort < 1 || *remotePort > 65535 {
		return usageError("setup")
	}
	if !connectDeviceID.MatchString(*device) || *device == "local" {
		return errors.New("端末の登録IDは英小文字か数字で始め、英小文字、数字、ハイフンで書いてください。local以外を指定してください")
	}
	if notifierInstalled() {
		return errors.New("このMacには通知アプリが入っています。接続先を変えるときは、通知アプリの設定を確かめてから変更してください")
	}
	root, err := filepath.Abs(*repo)
	if err != nil {
		return err
	}
	if !readOnlyCopy(root) {
		return errors.New("--tasks-repoには、Gitのプッシュ先をdisabled://で始まるように設定した記録のコピーを指定してください")
	}
	secretFile, err := filepath.Abs(*secret)
	if err != nil {
		return err
	}
	worker := schedule.Worker{Config: schedule.WorkerConfig{SecretFile: secretFile}}
	if _, err := worker.Credential(); err != nil {
		return err
	}
	ctx := context.Background()
	if err := requireDeveloperTools(ctx, program.XcodeSelect(), "-p"); err != nil {
		return err
	}
	tools, err := disk.OpenTools(home.Dir(os.Getenv))
	if err != nil {
		return err
	}
	defer tools.Close()
	bin, _, _, err := installBinary(tools)
	if err != nil {
		return err
	}
	localPort := strconv.Itoa(*port)
	return buildAndInstallNotifier(ctx, tools, bin, false, "--context", *kubeContext, "--namespace", *namespace,
		"--target", *target, "--port", localPort, "--remote-port", strconv.Itoa(*remotePort), "--site", "http://127.0.0.1:"+localPort,
		"--tasks-repo", root, "--place", *place, "--schedule-device", *device, "--schedule-secret-file", secretFile)
}
