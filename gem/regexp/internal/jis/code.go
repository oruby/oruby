// Package jis preserves the character codes of Japanese regexp input.
package jis

func IsEncoding(name string) bool {
	switch name {
	case "Windows-31J", "Shift_JIS", "EUC-JP":
		return true
	}
	return false
}

// Pack encodes one legacy character as an internal rune. ASCII stays
// unchanged, so the pattern parser can still recognize ASCII syntax.
func Pack(s string) uint32 {
	var code uint32
	for i := range len(s) {
		code = code<<8 | uint32(s[i])
	}
	return PackedCode(code)
}

// PackedCode preserves the numeric order of one-, two- and three-byte
// character codes. Valid three-byte EUC-JP starts with 0x8f.
func PackedCode(code uint32) uint32 {
	switch {
	case code < 0x80:
		return code
	case code <= 0xffff:
		return 0xf0000 + code
	default:
		return 0x100000 + code&0xffff
	}
}

// HeadWidth returns the expected width of a valid leading byte or zero
// for bytes that cannot begin a character.
func HeadWidth(first byte, enc string) int {
	if first < 128 {
		return 1
	}
	if enc == "EUC-JP" {
		switch {
		case first == 0x8e || 0xa1 <= first && first <= 0xfe:
			return 2
		case first == 0x8f:
			return 3
		}
	} else {
		switch {
		case 0xa1 <= first && first <= 0xdf:
			return 1
		case 0x81 <= first && first <= 0x9f || 0xe0 <= first && first <= 0xfc:
			return 2
		}
	}
	return 0
}

// Width returns zero for invalid and truncated characters.
func Width(s string, enc string) int {
	width := HeadWidth(s[0], enc)
	if width > len(s) {
		return 0
	}
	for i := 1; i < width; i++ {
		b := s[i]
		if enc == "EUC-JP" {
			if b < 0xa1 || b > 0xfe {
				return 0
			}
		} else if b < 0x40 || b == 0x7f || b > 0xfc {
			return 0
		}
	}
	return width
}
