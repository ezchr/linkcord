//go:build !windows

package gui

import "time"

func processCPU() (time.Duration, bool) { return 0, false }

func processMemory() (private, working uint64, ok bool) { return 0, 0, false }
