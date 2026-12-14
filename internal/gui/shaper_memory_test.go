package gui

import (
	"os"
	"runtime"
	"testing"
)

// Optional diagnostic: the heap a shaper with the symbol, CJK and Korean
// fonts keeps, and what building it again allocates.
func TestShaperMemory(t *testing.T) {
	if os.Getenv("LINKCORD_TEST_FONT_MEMORY") != "1" {
		t.Skip("LINKCORD_TEST_FONT_MEMORY is not set")
	}
	old := fontNeeds.Load()
	defer fontNeeds.Store(old)
	fontNeeds.Store(needSymbols | needCJK | needKorean)
	var ms runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&ms)
	base, alloc0 := ms.HeapAlloc, ms.TotalAlloc
	sh := newShaper("")
	runtime.GC()
	runtime.ReadMemStats(&ms)
	t.Logf("first shaper: retained %.1f MB, allocated %.1f MB",
		float64(ms.HeapAlloc-base)/(1<<20), float64(ms.TotalAlloc-alloc0)/(1<<20))
	alloc1 := ms.TotalAlloc
	sh2 := newShaper("Arial")
	runtime.GC()
	runtime.ReadMemStats(&ms)
	t.Logf("second shaper: allocated %.1f MB; both retained %.1f MB",
		float64(ms.TotalAlloc-alloc1)/(1<<20), float64(ms.HeapAlloc-base)/(1<<20))
	runtime.KeepAlive(sh)
	runtime.KeepAlive(sh2)
}
