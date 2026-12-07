//go:build !darwin

package main

import "errors"

func runSetupConnect([]string) error {
	return errors.New("lacia setup --connectはmacOSの通知アプリで使えます")
}
