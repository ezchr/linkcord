package gui

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func TestStillRoundTrip(t *testing.T) {
	src := image.NewNRGBA(image.Rect(3, 4, 13, 11))
	for y := 4; y < 11; y++ {
		for x := 3; x < 13; x++ {
			src.SetNRGBA(x, y, color.NRGBA{uint8(x * 20), uint8(y * 30), 7, uint8(100 + x)})
		}
	}
	want := toRGBA(src)
	var buf bytes.Buffer
	if err := encodeStill(&buf, want); err != nil {
		t.Fatal(err)
	}
	got, err := decodeStill(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got.Bounds() != want.Bounds() || !bytes.Equal(got.Pix, want.Pix) {
		t.Fatal("pixels changed on the way through the disk")
	}
	if _, err := decodeStill(bytes.NewReader([]byte("\x89PNG\r\n\x1a\n........"))); err == nil {
		t.Fatal("a PNG was read as a cached still")
	}
}
