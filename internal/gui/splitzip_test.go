package gui

import (
	"archive/zip"
	"bytes"
	"io"
	"math/rand"
	"os"
	"path/filepath"
	"testing"
)

// The parts joined back are a zip holding the file as it was.
func TestSplitZip(t *testing.T) {
	splitDir = t.TempDir()
	src := filepath.Join(t.TempDir(), "big.bin")
	data := make([]byte, 1000_003)
	rand.New(rand.NewSource(1)).Read(data)
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	parts, err := splitZip(src, 300_000)
	if err != nil {
		t.Fatal(err)
	}
	if len(parts) != 4 {
		t.Fatalf("%d parts, want 4", len(parts))
	}
	var joined bytes.Buffer
	for _, p := range parts {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if len(b) > 300_000 {
			t.Fatalf("part %s is %d bytes", p, len(b))
		}
		joined.Write(b)
	}
	zr, err := zip.NewReader(bytes.NewReader(joined.Bytes()), int64(joined.Len()))
	if err != nil {
		t.Fatal(err)
	}
	rc, err := zr.File[0].Open()
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	if zr.File[0].Name != "big.bin" || !bytes.Equal(got, data) {
		t.Fatal("the file did not come back as it was")
	}
}
