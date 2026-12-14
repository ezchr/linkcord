package gui

import (
	"bufio"
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"image"
	"image/draw"
	"io"
	"os"
	"strings"
	"time"
)

// Stills are kept on disk as their pixels, in the premultiplied RGBA the
// window draws, deflated at the fastest level. As PNGs they decoded to
// non-premultiplied NRGBA, which paint.NewImageOp then copied once more into
// RGBA: two pictures' worth for each one read back. Read now, the pixels
// inflate straight into the picture drawn.
const stillMagic = "LCRGBA1\x00"

// maxStillSide bounds a still read from disk, so a damaged file cannot ask
// for gigabytes.
const maxStillSide = 8192

func (im *images) stillPath(key string) string {
	return strings.TrimSuffix(im.path(key), ".png") + ".rgba"
}

func (im *images) fromDisk(key string) (image.Image, error) {
	if im.dir == "" || demoKey(key) {
		return nil, os.ErrNotExist
	}
	p := im.stillPath(key)
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Its time is the last use, which pruneDiskCache keeps the newest by.
	now := time.Now()
	_ = os.Chtimes(p, now, now)
	return decodeStill(bufio.NewReader(f))
}

func (im *images) toDisk(key string, img image.Image) {
	if im.dir == "" || demoKey(key) {
		return
	}
	var buf bytes.Buffer
	if err := encodeStill(&buf, toRGBA(img)); err != nil {
		return
	}
	writeFile(im.stillPath(key), buf.Bytes())
}

// toRGBA is img as the RGBA the window draws, img itself when it is one.
func toRGBA(img image.Image) *image.RGBA {
	if rgba, ok := img.(*image.RGBA); ok {
		return rgba
	}
	b := img.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

func encodeStill(w io.Writer, img *image.RGBA) error {
	b := img.Bounds()
	var head [len(stillMagic) + 8]byte
	copy(head[:], stillMagic)
	binary.LittleEndian.PutUint32(head[len(stillMagic):], uint32(b.Dx()))
	binary.LittleEndian.PutUint32(head[len(stillMagic)+4:], uint32(b.Dy()))
	if _, err := w.Write(head[:]); err != nil {
		return err
	}
	zw, err := flate.NewWriter(w, flate.BestSpeed)
	if err != nil {
		return err
	}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		i := img.PixOffset(b.Min.X, y)
		if _, err := zw.Write(img.Pix[i : i+b.Dx()*4]); err != nil {
			return err
		}
	}
	return zw.Close()
}

func decodeStill(r io.Reader) (*image.RGBA, error) {
	var head [len(stillMagic) + 8]byte
	if _, err := io.ReadFull(r, head[:]); err != nil {
		return nil, err
	}
	if string(head[:len(stillMagic)]) != stillMagic {
		return nil, errors.New("not a cached still")
	}
	w := int(binary.LittleEndian.Uint32(head[len(stillMagic):]))
	h := int(binary.LittleEndian.Uint32(head[len(stillMagic)+4:]))
	if w <= 0 || h <= 0 || w > maxStillSide || h > maxStillSide {
		return nil, errors.New("cached still of a wrong size")
	}
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	zr := flate.NewReader(r)
	defer zr.Close()
	if _, err := io.ReadFull(zr, img.Pix); err != nil {
		return nil, err
	}
	return img, nil
}
