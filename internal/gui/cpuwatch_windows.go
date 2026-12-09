package gui

import (
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// processCPU is the CPU time Linkcord has used, user and kernel.
func processCPU() (time.Duration, bool) {
	var c, e, k, u windows.Filetime
	if windows.GetProcessTimes(windows.CurrentProcess(), &c, &e, &k, &u) != nil {
		return 0, false
	}
	// The times are durations in 100 ns units, not dates.
	ticks := func(f windows.Filetime) int64 { return int64(f.HighDateTime)<<32 | int64(f.LowDateTime) }
	return time.Duration((ticks(k) + ticks(u)) * 100), true
}

// processMemoryCounters is Windows' PROCESS_MEMORY_COUNTERS_EX.
type processMemoryCounters struct {
	cb                         uint32
	pageFaultCount             uint32
	peakWorkingSetSize         uintptr
	workingSetSize             uintptr
	quotaPeakPagedPoolUsage    uintptr
	quotaPagedPoolUsage        uintptr
	quotaPeakNonPagedPoolUsage uintptr
	quotaNonPagedPoolUsage     uintptr
	pagefileUsage              uintptr
	peakPagefileUsage          uintptr
	privateUsage               uintptr
}

var procGetProcessMemoryInfo = windows.NewLazySystemDLL("kernel32.dll").NewProc("K32GetProcessMemoryInfo")

// processMemory is the memory Linkcord holds that is its own, the Private
// Bytes of Task Manager's details, and its working set.
func processMemory() (private, working uint64, ok bool) {
	if procGetProcessMemoryInfo.Find() != nil {
		return 0, 0, false
	}
	var m processMemoryCounters
	m.cb = uint32(unsafe.Sizeof(m))
	r, _, _ := procGetProcessMemoryInfo.Call(uintptr(windows.CurrentProcess()), uintptr(unsafe.Pointer(&m)), uintptr(m.cb))
	if r == 0 {
		return 0, 0, false
	}
	return uint64(m.privateUsage), uint64(m.workingSetSize), true
}
