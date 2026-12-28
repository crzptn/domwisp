package core

import (
	"unicode/utf8"

	"golang.org/x/text/encoding/unicode"
)

// decodeUTF8 leaves a partial final rune for the next streaming decode.
func (p *page) decodeUTF8(data []byte, stream, fatal bool) any {
	end := len(data)
	if stream && end > 0 {
		i := end - 1
		for i > 0 && end-i < utf8.UTFMax && !utf8.RuneStart(data[i]) {
			i--
		}
		if !utf8.FullRune(data[i:]) {
			end = i
		}
	}
	b := data[:end]
	if !utf8.Valid(b) {
		if fatal {
			panic(p.vm.NewTypeError("invalid UTF-8"))
		}
		b, _ = unicode.UTF8.NewDecoder().Bytes(b)
	}
	return map[string]any{"text": string(b), "read": end}
}
