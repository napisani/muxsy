package mux

import (
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// ParseView reads a screen captured with its escape sequences, as tmux's
// capture-pane -e writes it, with the cursor at column x of row y.
func ParseView(styled string, x, y int) View {
	var screen, typed strings.Builder
	var style muted
	for index := 0; index < len(styled); {
		if styled[index] != '\x1b' {
			end := index + 1
			for end < len(styled) && styled[end] != '\x1b' {
				end++
			}
			text := styled[index:end]
			screen.WriteString(text)
			if style.dim || style.grey {
				text = strings.Map(func(r rune) rune {
					if r == '\n' {
						return r
					}
					return ' '
				}, text)
			}
			typed.WriteString(text)
			index = end
			continue
		}
		sequence, params, length := escape(styled[index:])
		if sequence == 'm' {
			style = style.apply(params)
		}
		index += length
	}
	return View{Screen: screen.String(), Styled: styled, Typed: typed.String(), X: x, Y: y}
}

// Hash names the screen and cursor as drawn, so a caller can tell whether
// the pane still shows what it last saw; colors do not count.
func (v View) Hash() string {
	sum := sha256.Sum256([]byte(v.Screen + "\x00" + strconv.Itoa(v.X) + "," + strconv.Itoa(v.Y)))
	return hex.EncodeToString(sum[:8])
}

// escape measures the sequence at the start of text: a CSI sequence gives
// its final byte and parameters; an OSC, a charset designation (ESC ( B)
// or another escape gives none.
func escape(text string) (final byte, params string, length int) {
	if len(text) < 2 {
		return 0, "", len(text)
	}
	switch text[1] {
	case '[':
		for end := 2; end < len(text); end++ {
			if text[end] >= 0x40 && text[end] <= 0x7e {
				return text[end], text[2:end], end + 1
			}
		}
		return 0, "", len(text)
	case ']':
		for end := 2; end < len(text); end++ {
			if text[end] == '\a' {
				return 0, "", end + 1
			}
			if text[end] == '\x1b' && end+1 < len(text) && text[end+1] == '\\' {
				return 0, "", end + 2
			}
		}
		return 0, "", len(text)
	case '(', ')', '*', '+':
		return 0, "", min(3, len(text))
	}
	return 0, "", 2
}

// muted is what makes text look like a placeholder: faint, or grey, the
// other way agents mute one, whether bright black or a neutral extended
// colour such as Devin's.
type muted struct{ dim, grey bool }

// apply is the style after the SGR parameters params.
func (style muted) apply(params string) muted {
	codes := strings.FieldsFunc(params, func(r rune) bool { return r == ';' || r == ':' })
	if len(codes) == 0 {
		return muted{}
	}
	for index := 0; index < len(codes); index++ {
		code, _ := strconv.Atoi(codes[index])
		switch {
		case code == 0:
			style = muted{}
		case code == 2:
			style.dim = true
		case code == 22:
			style.dim = false
		case code == 90:
			style.grey = true
		case code >= 30 && code <= 39, code >= 91 && code <= 97:
			style.grey = false
		}
		if code == 38 || code == 48 || code == 58 {
			// An extended colour's own numbers are not codes.
			var channels []string
			if index+1 < len(codes) && codes[index+1] == "5" {
				channels = codes[index+2 : min(index+3, len(codes))]
				index += 2
			} else if index+1 < len(codes) && codes[index+1] == "2" {
				channels = codes[index+2 : min(index+5, len(codes))]
				index += 4
			}
			if code == 38 {
				style.grey = neutral(channels)
			}
		}
	}
	return style
}

// neutral reports whether an extended colour, one 256-colour index or three
// RGB channels, is a grey between black and white, as a placeholder is drawn.
func neutral(channels []string) bool {
	values := make([]int, 0, len(channels))
	for _, channel := range channels {
		value, err := strconv.Atoi(channel)
		if err != nil {
			return false
		}
		values = append(values, value)
	}
	switch len(values) {
	case 1:
		// 8 is bright black; 238 to 250 the middle of the greyscale ramp.
		return values[0] == 8 || (values[0] >= 238 && values[0] <= 250)
	case 3:
		return values[0] == values[1] && values[1] == values[2] && values[0] >= 0x40 && values[0] <= 0xc0
	}
	return false
}
