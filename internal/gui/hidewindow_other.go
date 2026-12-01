//go:build !windows

package gui

import "errors"

func relaunchLater(string) error { return errors.New("restarting is only done on Windows") }
