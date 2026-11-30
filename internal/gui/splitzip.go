package gui

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// splitDir holds the parts of files cut to fit Discord's upload limit.
var splitDir = filepath.Join(os.TempDir(), "linkcord-split")

// splitAttach zips the file at path, too big to send here, and cuts the zip
// into parts that each fit under limit, name.zip.001, .002 and so on, which
// 7-Zip or WinRAR open as one once all are downloaded. The parts are
// attached once ready.
func (c *chatView) splitAttach(path string, size, limit int64) {
	// Room for what Discord counts beyond the bytes.
	part := limit - 256<<10
	if part <= 0 {
		return
	}
	n := int((size + part - 1) / part)
	if free := maxAttachments - len(c.comp.files); n > free {
		c.sendErr = fmt.Sprintf(tr("\"%s\" is %s: it would take %d parts of %s, more than the %d files a message can carry."),
			filepath.Base(path), formatSize(uint64(size)), n, formatSize(uint64(part)), free)
		return
	}
	name := filepath.Base(path)
	c.showNotice(fmt.Sprintf(tr("Splitting %s into parts…"), name))
	go func() {
		parts, err := splitZip(path, part)
		c.u.post(func() {
			if err != nil {
				c.sendErr = "Could not split the file: " + err.Error()
				return
			}
			if len(c.comp.files)+len(parts) > maxAttachments {
				c.sendErr = fmt.Sprintf(tr("You can send up to %d files at once."), maxAttachments)
				return
			}
			for _, p := range parts {
				if info, err := os.Stat(p); err == nil {
					c.comp.files = append(c.comp.files, &pendingFile{path: p, name: filepath.Base(p), size: info.Size()})
				}
			}
			c.showNotice(fmt.Sprintf(tr("%s split into %d parts"), name, len(parts)))
		})
	}()
}

// splitZip writes path into a zip, stored as it is (what is big is mostly
// compressed already, and storing is fast), and cuts it into parts of at
// most part bytes. It returns the parts' paths.
func splitZip(path string, part int64) ([]string, error) {
	if err := os.MkdirAll(splitDir, 0o755); err != nil {
		return nil, err
	}
	dir, err := os.MkdirTemp(splitDir, "s")
	if err != nil {
		return nil, err
	}
	base := filepath.Base(path)
	zipPath := filepath.Join(dir, base+".zip")
	if err := writeZip(zipPath, path); err != nil {
		os.RemoveAll(dir)
		return nil, err
	}
	defer os.Remove(zipPath)
	in, err := os.Open(zipPath)
	if err != nil {
		return nil, err
	}
	defer in.Close()
	var parts []string
	for i := 1; ; i++ {
		p := filepath.Join(dir, fmt.Sprintf("%s.zip.%03d", base, i))
		out, err := os.Create(p)
		if err != nil {
			return nil, err
		}
		n, err := io.CopyN(out, in, part)
		cerr := out.Close()
		if n == 0 {
			os.Remove(p)
			break
		}
		parts = append(parts, p)
		if cerr != nil {
			return nil, cerr
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
	}
	return parts, nil
}

func writeZip(zipPath, path string) error {
	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil {
		return err
	}
	f, err := os.Create(zipPath)
	if err != nil {
		return err
	}
	zw := zip.NewWriter(f)
	h, err := zip.FileInfoHeader(info)
	if err == nil {
		h.Method = zip.Store
		var w io.Writer
		if w, err = zw.CreateHeader(h); err == nil {
			_, err = io.Copy(w, src)
		}
	}
	if cerr := zw.Close(); err == nil {
		err = cerr
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}
