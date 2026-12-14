//go:build !windows

package gui

import "os"

func mapFontFile(path string) ([]byte, error) { return os.ReadFile(path) }
