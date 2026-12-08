package cli

import (
	"io"
	"os"
	"strings"

	"rsc.io/qr"
)

// quietZone is the light margin a scanner needs around a code, in modules.
const quietZone = 4

// Black on bright white, whatever the terminal's own colors: a phone's
// camera reads dark modules on a light ground.
const (
	darkFg, darkBg   = "30", "40"
	lightFg, lightBg = "97", "107"
)

// qrBlock draws text as a QR code in a terminal, two modules a character with
// upper half blocks, so it stays square and fits beside a few lines of text.
func qrBlock(text string) (string, error) {
	code, err := qr.Encode(text, qr.L)
	if err != nil {
		return "", err
	}
	dark := func(x, y int) bool { return code.Black(x-quietZone, y-quietZone) }
	size := code.Size + 2*quietZone
	var out strings.Builder
	for y := 0; y < size; y += 2 {
		out.WriteString("  ")
		for x := range size {
			fg, bg := lightFg, lightBg
			if dark(x, y) {
				fg = darkFg
			}
			if dark(x, y+1) {
				bg = darkBg
			}
			out.WriteString("\x1b[" + fg + ";" + bg + "m▀")
		}
		out.WriteString("\x1b[0m\n")
	}
	return out.String(), nil
}

// terminal reports whether w is a terminal, where a code can be drawn.
func terminal(w io.Writer) bool {
	file, ok := w.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
