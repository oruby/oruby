package pure

import (
	"bytes"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
)

// String's encoding fits alongside the binary flag. Ordinary strings keep
// the same layout and avoid Japanese encoding work.
const (
	strFlagShiftJIS uint32 = 1 << (8 + iota)
	strFlagWindows31J
	strFlagEUCJP
	strJapaneseMask = strFlagShiftJIS | strFlagWindows31J | strFlagEUCJP
	strEncodingMask = strFlagBinary | strJapaneseMask | strFlagSingleByte | strSBIndexMask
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

func (mrb *MrbState) transcodeJapanese(dst Value, target uint32) Value {
	s := dst.str()
	source := s.flags & strEncodingMask
	if source == target || target == strFlagBinary {
		s.flags = s.flags&^strEncodingMask | target
		return dst
	}
	text := s.b
	if source&strJapaneseMask != 0 {
		if !japaneseValid(text, source) {
			return mrb.Raise(mrb.ClassGetUnder(mrb.EncodingClass(), "InvalidByteSequenceError"),
				"invalid byte sequence in Japanese string").Value()
		}
		var err error
		text, err = japaneseCodec(source).NewDecoder().Bytes(text)
		if err != nil || bytes.Contains(text, []byte("\uFFFD")) {
			return mrb.Raise(mrb.ClassGetUnder(mrb.EncodingClass(), "UndefinedConversionError"),
				"undefined conversion from Japanese string").Value()
		}
	} else if !utf8.Valid(text) {
		return mrb.Raise(mrb.ClassGetUnder(mrb.EncodingClass(), "InvalidByteSequenceError"),
			"invalid byte sequence in UTF-8").Value()
	}
	if target&strJapaneseMask != 0 {
		var err error
		text, err = japaneseCodec(target).NewEncoder().Bytes(text)
		if err != nil {
			return mrb.Raise(mrb.ClassGetUnder(mrb.EncodingClass(), "UndefinedConversionError"), err.Error()).Value()
		}
	}
	s.b = text
	s.flags = s.flags&^(strEncodingMask|strFlagShared) | target
	return dst
}
