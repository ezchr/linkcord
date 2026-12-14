package gui

import (
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"runtime/metrics"
	"runtime/pprof"
	"time"
)

// watchCPU records, once per run each, profiles beside the log when Linkcord
// uses much: a CPU profile when it keeps a whole core busy, and a heap
// profile when its memory passes memoryHigh. High use is seldom there when
// looked for, so what did it is kept for afterwards. It also logs, now and
// then, where its memory is: Go's heap or outside it (video decoders, the
// graphics driver). A file heap-now put beside the log has it record the
// heap at once. It is skipped while a profile is taken on purpose.
//
// The CPU limit is in cores, not a share of all of them: on a computer of
// 16 threads, a fifth of them is three cores, which Linkcord never reached
// while a heavy stream kept one busy.
func watchCPU() {
	if os.Getenv("LINKCORD_PROFILE") != "" {
		return
	}
	const (
		every      = 10 * time.Second
		cpuHigh    = 1.0 // cores
		needed     = 3   // checks in a row above it
		profile    = 20 * time.Second
		memoryHigh = 900 << 20
		logEvery   = 10 * time.Minute
	)
	last, ok := processCPU()
	if !ok {
		return
	}
	lastAt, high := time.Now(), 0
	cpuDone, memDone := false, false
	lastLog := time.Now()
	for range time.Tick(every) {
		now, ok := processCPU()
		if !ok {
			return
		}
		cores := (now - last).Seconds() / time.Since(lastAt).Seconds()
		last, lastAt = now, time.Now()

		// A file named heap-now beside the log asks for the heap now: what
		// it holds while a stream runs is not seen otherwise.
		dir := filepath.Dir(logPath())
		if os.Remove(filepath.Join(dir, "heap-now")) == nil {
			path := filepath.Join(dir, "heap-"+time.Now().Format("150405")+".pprof")
			writeHeapProfile(path)
			logMemory("heap recorded on request", cores, "path", path)
		}

		if private, _, ok := processMemory(); ok && private >= memoryHigh && !memDone {
			memDone = true
			path := filepath.Join(filepath.Dir(logPath()), "memory-high-heap.pprof")
			writeHeapProfile(path)
			logMemory("high memory use; recorded the heap", cores, "path", path)
			lastLog = time.Now()
		} else if time.Since(lastLog) >= logEvery {
			logMemory("memory", cores)
			lastLog = time.Now()
		}

		if cpuDone {
			continue
		}
		if cores < cpuHigh {
			high = 0
			continue
		}
		if high++; high < needed {
			continue
		}
		cpuDone = true
		// What the heap holds then is kept too: the collector running
		// without end is what high use has been.
		writeHeapProfile(filepath.Join(filepath.Dir(logPath()), "cpu-high-heap.pprof"))
		path := filepath.Join(filepath.Dir(logPath()), "cpu-high.pprof")
		f, err := os.Create(path)
		if err != nil {
			continue
		}
		logMemory("high CPU use; recording a profile", cores, "path", path)
		if err := pprof.StartCPUProfile(f); err != nil {
			f.Close()
			continue
		}
		time.Sleep(profile)
		pprof.StopCPUProfile()
		f.Close()
		// The use measured next is from after the profile.
		if now, ok := processCPU(); ok {
			last, lastAt = now, time.Now()
		}
	}
}

// writeHeapProfile writes what the heap holds to path.
func writeHeapProfile(path string) {
	h, err := os.Create(path)
	if err != nil {
		return
	}
	defer h.Close()
	pprof.Lookup("heap").WriteTo(h, 0)
}

// logMemory logs msg with where Linkcord's memory is, in MB: its own in all
// (Private Bytes), what Go holds and of that the live heap, the rest being
// outside Go, and how much of the CPU the collector has taken.
func logMemory(msg string, cores float64, args ...any) {
	s := []metrics.Sample{
		{Name: "/memory/classes/total:bytes"},
		{Name: "/memory/classes/heap/released:bytes"},
		{Name: "/gc/heap/live:bytes"},
		{Name: "/gc/cycles/total:gc-cycles"},
		{Name: "/cpu/classes/gc/total:cpu-seconds"},
		{Name: "/cpu/classes/total:cpu-seconds"},
	}
	metrics.Read(s)
	value := func(i int) float64 {
		switch s[i].Value.Kind() {
		case metrics.KindUint64:
			return float64(s[i].Value.Uint64())
		case metrics.KindFloat64:
			return s[i].Value.Float64()
		}
		return 0
	}
	mb := func(b float64) int { return int(b / (1 << 20)) }
	goMem := value(0) - value(1)
	private, working, _ := processMemory()
	gcShare := 0.0
	if total := value(5); total > 0 {
		gcShare = value(4) / total
	}
	slog.Info(msg, append([]any{
		"cores", float64(int(cores*100)) / 100,
		"private_mb", mb(float64(private)), "working_set_mb", mb(float64(working)),
		"go_mb", mb(goMem), "go_live_heap_mb", mb(value(2)), "outside_go_mb", mb(float64(private) - goMem),
		"gc_cycles", int(value(3)), "gc_cpu_share", float64(int(gcShare*1000)) / 1000,
		"goroutines", runtime.NumGoroutine(),
	}, args...)...)
}
