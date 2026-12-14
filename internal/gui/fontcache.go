package gui

import (
	"os"
	"slices"
	"sync"

	"gioui.org/font"
	"gioui.org/font/opentype"
)

// fontCacheKey is a font file and whether only its first face was parsed.
type fontCacheKey struct {
	path  string
	first bool
}

// parsedFonts are the faces of every font file parsed so far, so that a
// shaper made again parses only the files it newly needs. The faces are
// safe to share between shapers. Files that could not be read are not kept,
// so that they are tried again.
var parsedFonts struct {
	sync.Mutex
	faces map[fontCacheKey][]font.FontFace
}

// parseFontFile returns the faces of the font file at path, all of them or
// only the first, parsing it only the first time. mapped has the file
// memory-mapped, its tables read in place rather than copied into the heap:
// for files that are never rewritten, such as Windows' own fonts.
func parseFontFile(path string, first, mapped bool) ([]font.FontFace, error) {
	key := fontCacheKey{path, first}
	parsedFonts.Lock()
	defer parsedFonts.Unlock()
	if faces, ok := parsedFonts.faces[key]; ok {
		return slices.Clip(faces), nil
	}
	var data []byte
	var err error
	if mapped {
		data, err = mapFontFile(path)
	} else {
		data, err = os.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}
	var faces []font.FontFace
	if first {
		var face font.FontFace
		face, err = opentype.ParseFirst(data)
		faces = []font.FontFace{face}
	} else {
		faces, err = opentype.ParseCollection(data)
	}
	if err != nil {
		return nil, err
	}
	if parsedFonts.faces == nil {
		parsedFonts.faces = make(map[fontCacheKey][]font.FontFace)
	}
	parsedFonts.faces[key] = faces
	return slices.Clip(faces), nil
}
