package ui

import (
	_ "embed"
	"log"

	"gioui.org/font"
	"gioui.org/font/gofont"
	"gioui.org/font/opentype"
)

// notoEmoji is Google's monochrome emoji font (SIL OFL, see fonts/OFL.txt).
// The system's color emoji font is usually COLRv1, which Gio can't draw;
// a one-color emoji also takes the ink color of the theme, like the text
// around it.
//
//go:embed fonts/NotoEmoji.ttf
var notoEmoji []byte

// fontCollection is the bundled fonts; the shaper adds the system fonts
// (Inter, the serif faces) and falls back across all of them.
func fontCollection() []font.FontFace {
	faces := gofont.Collection()
	emoji, err := opentype.ParseCollection(notoEmoji)
	if err != nil {
		log.Printf("emoji font: %v", err)
		return faces
	}
	return append(faces, emoji...)
}
