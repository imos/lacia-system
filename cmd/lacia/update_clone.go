package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/imos/lacia-system/internal/home"
)

// cloneSource is the clone this machine was set up from, or empty when it
// was set up from a release.
func cloneSource() string {
	src, err := sourceDir()
	if info, statErr := os.Stat(src); err == nil && statErr == nil && info.IsDir() {
		return src
	}
	return ""
}

// sourceDir is the clone lacia update builds from: the source in the
// settings of the machine, or else src in the directory of the tool, which
// may be missing. A source written in the settings must be there: without
// it, lacia update would put a release over a build from the clone.
func sourceDir() (string, error) {
	src, err := machineSetting("source")
	switch {
	case err != nil:
		return "", err
	case src == "":
		return filepath.Join(home.Dir(os.Getenv), "src"), nil
	case !pathExists(src):
		return "", fmt.Errorf("端末の設定のsourceに書いた本体のクローン（%s）がありません", src)
	}
	return src, nil
}
