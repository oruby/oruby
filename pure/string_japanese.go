package pure

import (
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
)

// String's encoding fits alongside the binary flag. Ordinary strings keep
// the same layout and avoid Japanese encoding work.
const (
	strFlagShiftJIS uint32 = 1 << (8 + iota)
	strFlagWindows31J
	strFlagEUCJP
	strFlagUSASCII  uint32 = 1 << 7
	strJapaneseMask        = strFlagShiftJIS | strFlagWindows31J | strFlagEUCJP
	strEncodingMask        = strFlagBinary | strFlagUSASCII | strJapaneseMask | strFlagSingleByte | strSBIndexMask
)

func japaneseCodec(flags uint32) encoding.Encoding {
	if flags&strFlagEUCJP != 0 {
		return japanese.EUCJP
	}
	return japanese.ShiftJIS
}

// japaneseCharWidth returns zero for an invalid or truncated character.
func japaneseCharWidth(b []byte, flags uint32) int {
	first := b[0]
	if first < 128 {
		return 1
	}
	if flags&strFlagEUCJP != 0 {
		double := func(b byte) bool { return b >= 0xa1 && b <= 0xfe }
		switch {
		case first == 0x8e && len(b) >= 2 && double(b[1]):
			return 2
		case first == 0x8f && len(b) >= 3 && double(b[1]) && double(b[2]):
			return 3
		case double(first) && len(b) >= 2 && double(b[1]):
			return 2
		}
		return 0
	}
	if 0xa1 <= first && first <= 0xdf {
		return 1
	}
	if len(b) >= 2 && (0x81 <= first && first <= 0x9f || 0xe0 <= first && first <= 0xfc) {
		if trail := b[1]; 0x40 <= trail && trail <= 0xfc && trail != 0x7f {
			return 2
		}
	}
	return 0
}

func japaneseValid(b []byte, flags uint32) bool {
	for len(b) > 0 {
		width := japaneseCharWidth(b, flags)
		if width == 0 {
			return false
		}
		b = b[width:]
	}
	return true
}
