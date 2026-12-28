// Package safetext makes text from Tasks safe to show on a terminal.
package safetext

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// Escape replaces control characters, bidi controls and bytes that are not UTF-8 with escaped forms.
func Escape(text string) string {
	var escaped strings.Builder
	for len(text) > 0 {
		character, size := utf8.DecodeRuneInString(text)
		switch {
		case character == utf8.RuneError && size == 1:
			fmt.Fprintf(&escaped, `\x%02x`, text[0])
		case character < 0x20 || character == 0x7f:
			fmt.Fprintf(&escaped, `\x%02x`, character)
		case IsUnsafe(character):
			fmt.Fprintf(&escaped, `\u%04x`, character)
		default:
			escaped.WriteRune(character)
		}
		text = text[size:]
	}
	return escaped.String()
}

// IsUnsafe reports whether a character can control a terminal or change the order in which it shows text:
// C0 and C1 controls, DEL and bidi controls.
func IsUnsafe(character rune) bool {
	return character < 0x20 || character == 0x7f || isC1Control(character) || isBidiControl(character)
}

func isC1Control(character rune) bool {
	return character >= 0x80 && character <= 0x9f
}

func isBidiControl(character rune) bool {
	return (character >= 0x202a && character <= 0x202e) || (character >= 0x2066 && character <= 0x2069)
}
