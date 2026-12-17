package mrbre

type japaneseClass struct {
	name   string
	ranges []span
}

type japaneseFold struct{ upper, lower uint32 }

func japaneseFolds(encoding CharacterEncoding) []japaneseFold {
	if encoding == CharacterEUCJP {
		return eucJPFolds[:]
	}
	return shiftJISFolds[:]
}

func (cc *charClass) addJapaneseProperty(name string, encoding CharacterEncoding) bool {
	properties := shiftJISClasses[:]
	switch encoding {
	case CharacterWindows31J:
		properties = windows31JClasses[:]
	case CharacterEUCJP:
		properties = eucJPClasses[:]
	}
	for _, property := range properties {
		if property.name == name {
			for _, r := range property.ranges {
				cc.addSpan(r.lo, r.hi)
			}
			return true
		}
	}
	return false
}

func japaneseCaseUnfold(cp uint32, encoding CharacterEncoding, out []uint32) []uint32 {
	if cp < 128 {
		fold := asciiFold(cp)
		if fold != cp {
			return append(out, fold)
		}
		if 'a' <= cp && cp <= 'z' {
			return append(out, cp-('a'-'A'))
		}
		return out
	}
	for _, pair := range japaneseFolds(encoding) {
		if cp == pair.upper {
			return append(out, pair.lower)
		}
		if cp == pair.lower {
			return append(out, pair.upper)
		}
	}
	return out
}

func asciiFold(cp uint32) uint32 {
	if 'A' <= cp && cp <= 'Z' {
		return cp + ('a' - 'A')
	}
	return cp
}

func japaneseCaseFold(cp uint32, encoding CharacterEncoding) uint32 {
	if cp < 128 {
		return asciiFold(cp)
	}
	for _, pair := range japaneseFolds(encoding) {
		if cp == pair.upper {
			return pair.lower
		}
	}
	return cp
}

func (cc *charClass) closeJapaneseFolding(cross charClass, encoding CharacterEncoding) {
	cc.closeASCIIFolding(&cross)
	for _, pair := range japaneseFolds(encoding) {
		if cc.holdsRange(pair.upper) || cc.holdsRange(pair.lower) {
			cc.addRange(pair.upper, pair.upper)
			cc.addRange(pair.lower, pair.lower)
		}
	}
}
