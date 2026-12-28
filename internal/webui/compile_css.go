package webui

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/evanw/esbuild/pkg/api"
)

type cssRuleMarker struct {
	name   string
	source int
}

func unsupportedCSSModuleRule(body, file string) []api.Message {
	probe, markers := markCSSModuleRules(body)
	if len(markers) == 0 {
		return nil
	}
	// Only esbuild can distinguish nested rules from declaration data. Its
	// namespace warning fires on a parsed at-rule, not on a token in a value.
	check := api.Transform(probe, api.TransformOptions{
		Loader:   api.LoaderLocalCSS,
		LogLevel: api.LogLevelSilent,
	})
	lines := cssLineStarts(probe)
	var sourceLines []int
	warnings := []api.Message{}
	for _, message := range check.Warnings {
		at := message.Location
		if message.ID != "unsupported-@namespace" || at == nil || at.Line < 1 || at.Line > len(lines) {
			continue
		}
		marker, ok := markers[lines[at.Line-1]+at.Column]
		if !ok {
			continue
		}
		if sourceLines == nil {
			sourceLines = cssLineStarts(body)
		}
		line, exact := slices.BinarySearch(sourceLines, marker.source)
		if exact {
			line++
		}
		warnings = append(warnings, api.Message{
			Text: "unsupported CSS module rule " + marker.name,
			Location: &api.Location{
				File:   file,
				Line:   line,
				Column: marker.source - sourceLines[line-1],
			},
		})
	}
	return warnings
}

func markCSSModuleRules(body string) (string, map[int]cssRuleMarker) {
	var probe strings.Builder
	markers := map[int]cssRuleMarker{}
	copied := 0
	start := len(body) - len(strings.TrimPrefix(body, "\ufeff"))
	for start < len(body) {
		start = skipCSSSpace(body, start)
		if start == len(body) {
			break
		}
		if strings.HasPrefix(body[start:], "<!--") {
			start += len("<!--")
			continue
		}
		if strings.HasPrefix(body[start:], "-->") {
			start += len("-->")
			continue
		}
		if name, end := cssModuleRuleHead(body, start); name != "" {
			probe.WriteString(body[copied:start])
			markers[probe.Len()] = cssRuleMarker{name: name, source: start}
			probe.WriteString("@namespace")
			copied = end
		}
		start = cssBoundary(body, start, ";{}") + 1
	}
	if len(markers) == 0 {
		return "", markers
	}
	probe.WriteString(body[copied:])
	return probe.String(), markers
}

func cssModuleRuleHead(body string, start int) (string, int) {
	switch body[start] {
	case '@':
		name, end := cssName(body, start+1)
		if strings.EqualFold(name, "value") {
			return "@value", end
		}
	case ':':
		start++
		for strings.HasPrefix(body[start:], "/*") {
			start = skipCSSComment(body, start)
		}
		name, nameEnd := cssName(body, start)
		if !strings.EqualFold(name, "import") || nameEnd == len(body) || body[nameEnd] != '(' {
			break
		}
		end := cssBoundary(body, nameEnd+1, ")")
		if end < len(body) {
			end = skipCSSSpace(body, end+1)
			if end < len(body) && body[end] == '{' {
				return ":import()", nameEnd
			}
		}
	}
	return "", start
}

// cssBoundary ignores delimiters inside CSS component values.
func cssBoundary(body string, start int, stops string) int {
	var inline [8]byte
	closers := inline[:0]
	for i := start; i < len(body); {
		i = skipCSSSpace(body, i)
		if i == len(body) {
			break
		}
		c := body[i]
		if len(closers) == 0 && strings.IndexByte(stops, c) >= 0 {
			return i
		}
		if n := len(closers); n > 0 && closers[n-1] == c {
			closers = closers[:n-1]
			i++
			continue
		}
		switch {
		case c == '(':
			closers = append(closers, ')')
		case c == '[':
			closers = append(closers, ']')
		case c == '{':
			closers = append(closers, '}')
		case c == '\'' || c == '"':
			i = skipCSSDelimited(body, i+1, c)
			continue
		case cssNameByte(c) || c == '\\':
			name, end := cssName(body, i)
			i = end
			if strings.EqualFold(name, "url") && i < len(body) && body[i] == '(' {
				i = skipUnquotedCSSURL(body, i)
			}
			continue
		}
		i++
	}
	return len(body)
}

func skipCSSSpace(body string, i int) int {
	for i < len(body) {
		switch {
		case cssSpace(body[i]):
			i++
		case strings.HasPrefix(body[i:], "/*"):
			i = skipCSSComment(body, i)
		default:
			return i
		}
	}
	return i
}

func skipCSSComment(body string, i int) int {
	end := strings.Index(body[i+2:], "*/")
	if end == -1 {
		return len(body)
	}
	return i + end + 4
}

func skipUnquotedCSSURL(body string, open int) int {
	i := open + 1
	for i < len(body) && cssSpace(body[i]) {
		i++
	}
	if i < len(body) && (body[i] == '\'' || body[i] == '"') {
		return open
	}
	// In an unquoted URL, slash-star is part of the URL, not a comment.
	return skipCSSDelimited(body, i, ')')
}

func skipCSSDelimited(body string, i int, delimiter byte) int {
	for i < len(body) {
		switch body[i] {
		case delimiter:
			return i + 1
		case '\\':
			_, i = cssEscape(body, i+1)
		default:
			i++
		}
	}
	return i
}

func cssName(body string, start int) (string, int) {
	var name strings.Builder
	i := start
	for {
		literal := i
		for i < len(body) && cssNameByte(body[i]) {
			i++
		}
		if i == len(body) || body[i] != '\\' {
			if literal == start {
				return body[start:i], i
			}
			name.WriteString(body[literal:i])
			return name.String(), i
		}
		name.WriteString(body[literal:i])
		r, end := cssEscape(body, i+1)
		name.WriteRune(r)
		i = end
	}
}

func cssEscape(body string, i int) (rune, int) {
	if i == len(body) {
		return utf8.RuneError, i
	}
	var value rune
	end := i
	for end < min(i+6, len(body)) {
		c := body[end]
		if 'A' <= c && c <= 'F' {
			c += 'a' - 'A'
		}
		digit := strings.IndexByte("0123456789abcdef", c)
		if digit < 0 {
			break
		}
		value = 16*value + rune(digit)
		end++
	}
	if end == i {
		r, size := utf8.DecodeRuneInString(body[i:])
		return r, i + size
	}
	if end < len(body) && cssSpace(body[end]) {
		end++
		if body[end-1] == '\r' && end < len(body) && body[end] == '\n' {
			end++
		}
	}
	return value, end
}

func cssNameByte(c byte) bool {
	return c >= 0x80 || c == '-' || c == '_' || ('a' <= c && c <= 'z') ||
		('A' <= c && c <= 'Z') || ('0' <= c && c <= '9')
}

func cssSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f'
}

func cssLineStarts(body string) []int {
	starts := []int{0}
	for i, r := range body {
		switch r {
		case '\n':
			if i > 0 && body[i-1] == '\r' {
				starts[len(starts)-1] = i + 1
			} else {
				starts = append(starts, i+1)
			}
		case '\r', '\u2028', '\u2029':
			starts = append(starts, i+utf8.RuneLen(r))
		}
	}
	return starts
}
