package gui

import (
	"os"
	"syscall"
	"unsafe"
)

// mapFontFile maps the file into memory, copy-on-write, for as long as the
// process runs: its pages are read from the file when used and can be
// dropped by Windows, rather than held in the Go heap.
func mapFontFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := st.Size()
	if size == 0 || int64(int(size)) != size {
		return os.ReadFile(path)
	}
	m, err := syscall.CreateFileMapping(syscall.Handle(f.Fd()), nil, syscall.PAGE_WRITECOPY, 0, 0, nil)
	if err != nil {
		return os.ReadFile(path)
	}
	defer syscall.CloseHandle(m)
	addr, err := syscall.MapViewOfFile(m, syscall.FILE_MAP_COPY, 0, 0, 0)
	if err != nil {
		return os.ReadFile(path)
	}
	// The view is memory outside the Go heap, never unmapped.
	p := *(*unsafe.Pointer)(unsafe.Pointer(&addr))
	return unsafe.Slice((*byte)(p), int(size)), nil
}
