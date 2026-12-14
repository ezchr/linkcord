//go:build windows && !no_voice

package golive

import (
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32Heaps        = syscall.NewLazyDLL("kernel32.dll")
	procGetProcessHeaps  = kernel32Heaps.NewProc("GetProcessHeaps")
	procHeapCompactHeaps = kernel32Heaps.NewProc("HeapCompact")
)

// releaseNativeLater hands back to Windows, a few seconds after a stream or
// a watch ended, the free memory of the C heaps: the encoder's and decoder's
// buffers stayed committed after they were freed, about 80 MB after one
// stream on a computer that measured it.
func releaseNativeLater() {
	go func() {
		time.Sleep(3 * time.Second)
		compactHeaps()
	}()
}

func compactHeaps() {
	var hs [64]uintptr
	n, _, _ := procGetProcessHeaps.Call(uintptr(len(hs)), uintptr(unsafe.Pointer(&hs[0])))
	for i := 0; i < int(n) && i < len(hs); i++ {
		procHeapCompactHeaps.Call(hs[i], 0)
	}
}
