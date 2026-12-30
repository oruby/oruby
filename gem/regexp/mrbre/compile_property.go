// Port of: mrbgems/mruby-regexp/src/re_compile.c (character properties).
// See mruby's LICENSE.

package mrbre

import "strings"

var propGCLongNames = map[string]string{
	"lc":                   "Lu Ll Lt",
	"casedletter":          "Lu Ll Lt",
	"letter":               "L",
	"uppercaseletter":      "Lu",
	"lowercaseletter":      "Ll",
	"titlecaseletter":      "Lt",
	"modifierletter":       "Lm",
	"otherletter":          "Lo",
	"mark":                 "M",
	"combiningmark":        "M",
	"nonspacingmark":       "Mn",
	"spacingmark":          "Mc",
	"enclosingmark":        "Me",
	"number":               "N",
	"decimalnumber":        "Nd",
	"letternumber":         "Nl",
	"othernumber":          "No",
	"punctuation":          "P",
	"connectorpunctuation": "Pc",
	"dashpunctuation":      "Pd",
	"openpunctuation":      "Ps",
	"closepunctuation":     "Pe",
	"initialpunctuation":   "Pi",
	"finalpunctuation":     "Pf",
	"otherpunctuation":     "Po",
	"symbol":               "S",
	"mathsymbol":           "Sm",
	"currencysymbol":       "Sc",
	"modifiersymbol":       "Sk",
	"othersymbol":          "So",
	"separator":            "Z",
	"spaceseparator":       "Zs",
	"lineseparator":        "Zl",
	"paragraphseparator":   "Zp",
	"other":                "C",
	"control":              "Cc",
	"format":               "Cf",
	"privateuse":           "Co",
	"surrogate":            "Cs",
	"unassigned":           "Cn",
	"assigned":             "L M N P S Z Cc Cf Co Cs", // ORuby's
}

func normalizeProperty(name string) string {
	var b strings.Builder
	for i := 0; i < len(name); i++ {
		ch := name[i]
		switch ch {
		case '_', '-', ' ':
			continue
		}
		if 'A' <= ch && ch <= 'Z' {
			ch += 'a' - 'A'
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func gcMask(codes string) uint32 {
	var mask uint32
	for code := range strings.FieldsSeq(codes) {
		for i, gc := range rePropGcNames {
			if len(code) > 0 && (code[0]|32) == (gc[0]|32) &&
				(len(code) == 1 || len(code) == 2 && (code[1]|32) == gc[1]) {
				mask |= 1 << i
			}
		}
	}
	return mask
}

func (cc *charClass) addRuns(runs []uint32, bits uint, admits func(uint32) bool) {
	mask := uint32(1<<bits) - 1
	for i, entry := range runs {
		if !admits(entry & mask) {
			continue
		}
		hi := uint32(maxCodepoint)
		if i+1 < len(runs) {
			hi = (runs[i+1] >> bits) - 1
		}
		cc.addSpan(entry>>bits, hi)
	}
}

func (cc *charClass) addProperty(name string) bool {
	mask := gcMask(name)
	if codes := propGCLongNames[name]; codes != "" {
		mask = gcMask(codes)
	}
	if mask != 0 {
		cc.addRuns(rePropGcRuns[:], rePropGcBits, func(v uint32) bool { return mask&(1<<v) != 0 })
		return true
	}
	for i, known := range rePropEmojiNames {
		if name == normalizeProperty(known) {
			cc.addRuns(rePropEmojiRuns[:], rePropEmojiBits, func(v uint32) bool { return v&(1<<i) != 0 })
			return true
		}
	}
	if name == "ri" || name == "regionalindicator" {
		cc.addRange(0x1f1e6, 0x1f1ff)
		return true
	}
	for i, known := range reScriptNames {
		if name == known {
			cc.addRuns(reScriptRuns[:], reScriptBits, func(v uint32) bool { return v == uint32(i) })
			return true
		}
	}
	for _, alias := range reScriptAliases {
		if name == alias.name {
			cc.addRuns(reScriptRuns[:], reScriptBits, func(v uint32) bool { return v == uint32(alias.script) })
			return true
		}
	}
	return false
}

func atProperty(s string) bool {
	return strings.HasPrefix(s, `\p{`) || strings.HasPrefix(s, `\P{`)
}

func (c *compiler) classAddProperty(cc, ascii *charClass, outer bool) bool {
	c.usesProperty = true
	negated := c.nextChar() == 'P'
	c.pos++ // '{'
	if c.take('^') {
		negated = !negated
	}
	end := strings.IndexByte(c.source[c.pos:], '}')
	if end < 0 {
		c.fail("invalid character property name")
	}
	raw := c.source[c.pos : c.pos+end]
	c.pos += end + 1
	name := normalizeProperty(raw)
	invert := negated && !outer

	drop := ""
	if name == "punct" {
		drop = "$+<=>^`|~"
	}
	if len(name) <= 24 && c.classAddPosix(cc, ascii, name, invert, drop, false) {
		return negated
	}
	var set charClass
	ok := false
	if c.encoding.japanese() {
		ok = set.addJapaneseProperty(name, c.encoding)
		if !ok {
			c.fail("invalid character property name {" + raw + "}")
		}
	} else if len(name) <= 24 {
		ok = set.addProperty(name)
	}
	if !ok {
		c.fail("character property {" + raw + "} is not supported")
	}
	if invert {
		c.classComplement(&set)
	}
	c.classUnion(cc, &set)
	return negated
}
