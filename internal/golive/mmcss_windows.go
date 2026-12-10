//go:build windows && !no_voice

package golive

import (
	"runtime"
	"unsafe"

	"golang.org/x/sys/windows"
)

// avrt is the multimedia class scheduler's library, loaded when a stream
// first needs it.
var (
	avrt                            = windows.NewLazySystemDLL("avrt.dll")
	avSetMmThreadCharacteristics    = avrt.NewProc("AvSetMmThreadCharacteristicsW")
	avRevertMmThreadCharacteristics = avrt.NewProc("AvRevertMmThreadCharacteristics")
)

// mmcssThread locks the goroutine to its thread and has Windows' multimedia
// class scheduler run that thread as a capture task, as Discord's client
// does its capture, encoding and sending threads: a game or a busy
// processor then holds back the stream's pictures less. A "Games" task
// where the system has no "Capture" one. What it returns undoes both, and
// is called on the same goroutine.
func mmcssThread() (undo func()) {
	runtime.LockOSThread()
	var h uintptr
	if avSetMmThreadCharacteristics.Find() == nil && avRevertMmThreadCharacteristics.Find() == nil {
		for _, task := range []string{"Capture", "Games"} {
			name, err := windows.UTF16PtrFromString(task)
			if err != nil {
				continue
			}
			var index uint32
			if h, _, _ = avSetMmThreadCharacteristics.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&index))); h != 0 {
				break
			}
		}
	}
	return func() {
		if h != 0 {
			avRevertMmThreadCharacteristics.Call(h)
		}
		runtime.UnlockOSThread()
	}
}
