package gui

import "syscall"

var (
	kernel32Trim            = syscall.NewLazyDLL("kernel32.dll")
	procGetProcessHeap      = kernel32Trim.NewProc("GetProcessHeap")
	procHeapCompact         = kernel32Trim.NewProc("HeapCompact")
	procSetProcessWorkingSz = kernel32Trim.NewProc("SetProcessWorkingSetSize")
)

// trimWorkingSet compacts the process heap and has Windows take out of the
// working set every page it can: Task Manager's Memory column is the private
// working set. Pages used again come back as they are touched.
func trimWorkingSet() {
	if h, _, _ := procGetProcessHeap.Call(); h != 0 {
		procHeapCompact.Call(h, 0)
	}
	self, _ := syscall.GetCurrentProcess()
	procSetProcessWorkingSz.Call(uintptr(self), ^uintptr(0), ^uintptr(0))
}
