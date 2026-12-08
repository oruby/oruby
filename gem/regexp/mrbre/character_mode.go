package mrbre

// CharacterEncoding selects class and boundary semantics for the input.
type CharacterEncoding uint8

const (
	CharacterUTF8 CharacterEncoding = iota
	CharacterBinary
	CharacterWindows31J
	CharacterShiftJIS
	CharacterEUCJP
)

func (e CharacterEncoding) japanese() bool { return e >= CharacterWindows31J && e <= CharacterEUCJP }

const (
	boundaryDefault uint8 = iota
	boundaryASCII
	boundaryJapanese
)

func (c *compiler) boundaryMode() uint8 {
	switch {
	case c.flags&flagASCIIRange != 0 || c.encoding == CharacterBinary:
		return boundaryASCII
	case c.encoding.japanese():
		return boundaryJapanese
	default:
		return boundaryDefault
	}
}

func (c *compiler) addShorthand(cc, ascii *charClass, ch int) {
	if c.flags&flagFullRange != 0 && ch|32 != 'h' {
		var name string
		switch ch | 32 {
		case 'w':
			name = "word"
		case 'd':
			name = "digit"
		case 's':
			name = "space"
		}
		c.classAddPosix(cc, ascii, name, ch != ch|32, "", true)
		return
	}
	if ch|32 == 'w' {
		ascii.shorthand(ch)
	} else {
		cc.shorthand(ch)
	}
}
