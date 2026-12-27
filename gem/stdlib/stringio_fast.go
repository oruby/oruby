//go:build !oruby_pure

package stdlib

import (
	"bytes"
	"unsafe"

	"github.com/oruby/oruby"
)

// utf8CharLen returns the byte length of the UTF-8 character starting at pos,
// matching stringio.rb's __utf8_len (invalid/truncated bytes count as 1).
func utf8CharLen(b []byte, pos int) int {
	c := b[pos]
	if c < 0x80 || c < 0xc2 || c > 0xf4 {
		return 1
	}
	size := len(b)
	if c < 0xe0 {
		if pos+2 <= size && (b[pos+1]&0xc0) == 0x80 {
			return 2
		}
		return 1
	}
	n := 4
	if c < 0xf0 {
		n = 3
	}
	if pos+n > size {
		return 1
	}
	b1 := b[pos+1]
	lo := byte(0x80)
	hi := byte(0xbf)
	switch c {
	case 0xe0:
		lo = 0xa0
	case 0xf0:
		lo = 0x90
	case 0xed:
		hi = 0x9f
	case 0xf4:
		hi = 0x8f
	}
	if b1 < lo || b1 > hi {
		return 1
	}
	if (b[pos+2]&0xc0) != 0x80 || (n == 4 && (b[pos+3]&0xc0) != 0x80) {
		return 1
	}
	return n
}

func strBytesView(mrb *oruby.MrbState, sv oruby.Value) []byte {
	ptr, n := oruby.RStringMem(sv)
	if n <= 0 || ptr == nil {
		return nil
	}
	return unsafe.Slice(ptr, n)
}

func defineStringIOFast(mrb *oruby.MrbState) {
	cSIO := mrb.ClassGet("StringIO")
	symReadable := mrb.Intern("@readable")
	symString := mrb.Intern("@string")
	symPos := mrb.Intern("@pos")
	symLineno := mrb.Intern("@lineno")
	symEncoding := mrb.Intern("@encoding")

	cSIO.DefineMethod("__next_line", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		if !mrb.IVGet(self, symReadable).Bool() || !mrb.IVGet(self, symEncoding).IsNil() {
			return mrb.FalseValue()
		}
		sv := mrb.IVGet(self, symString)
		if !sv.IsString() || oruby.StrBinary(sv) {
			return mrb.FalseValue()
		}
		b := strBytesView(mrb, sv)
		size := len(b)
		pos := mrb.IVGet(self, symPos).Int()
		if pos < 0 || pos >= size {
			return mrb.NilValue()
		}
		chomp, limVal := mrb.GetArgs2()
		useChomp := chomp.Bool()
		var stop, lineLen int
		if limVal.IsNil() {
			idx := bytes.IndexByte(b[pos:], '\n')
			if idx >= 0 {
				stop = pos + idx + 1
				if useChomp {
					if idx > 0 && b[pos+idx-1] == '\r' {
						lineLen = idx - 1
					} else {
						lineLen = idx
					}
				} else {
					lineLen = idx + 1
				}
			} else {
				stop = size
				lineLen = stop - pos
			}
		} else if limVal.Type() == oruby.MrbTTInteger && limVal.Int() > 0 {
			lim := limVal.Int()
			end := pos + lim
			if end > size {
				end = size
			}
			idx := bytes.IndexByte(b[pos:end], '\n')
			if idx >= 0 {
				stop = pos + idx + 1
				if useChomp {
					if idx > 0 && b[pos+idx-1] == '\r' {
						lineLen = idx - 1
					} else {
						lineLen = idx
					}
				} else {
					lineLen = idx + 1
				}
			} else if end >= size {
				stop = size
				lineLen = stop - pos
			} else {
				cur := pos
				for cur < end {
					cur += utf8CharLen(b, cur)
				}
				if cur > size {
					cur = size
				}
				stop = cur
				lineLen = stop - pos
			}
		} else {
			return mrb.FalseValue()
		}
		line, err := mrb.StrByteSubseq(sv, pos, lineLen)
		if err != nil {
			return mrb.RaiseError(err)
		}
		_ = mrb.IVSet(self, symPos, mrb.FixnumValue(stop))
		lineno := mrb.IVGet(self, symLineno).Int()
		_ = mrb.IVSet(self, symLineno, mrb.FixnumValue(lineno+1))
		return line
	}, mrb.ArgsReq(2))

	cSIO.DefineMethod("__read_all_lines", func(mrb *oruby.MrbState, self oruby.Value) oruby.MrbValue {
		if !mrb.IVGet(self, symReadable).Bool() || !mrb.IVGet(self, symEncoding).IsNil() {
			return mrb.FalseValue()
		}
		sv := mrb.IVGet(self, symString)
		if !sv.IsString() || oruby.StrBinary(sv) {
			return mrb.FalseValue()
		}
		b := strBytesView(mrb, sv)
		size := len(b)
		pos := mrb.IVGet(self, symPos).Int()
		if pos < 0 {
			return mrb.FalseValue()
		}
		useChomp := mrb.GetArgsFirst().Bool()
		lines := mrb.AryNew()
		n := 0
		for pos < size {
			idx := bytes.IndexByte(b[pos:], '\n')
			var stop, lineLen int
			if idx >= 0 {
				stop = pos + idx + 1
				if useChomp {
					if idx > 0 && b[pos+idx-1] == '\r' {
						lineLen = idx - 1
					} else {
						lineLen = idx
					}
				} else {
					lineLen = idx + 1
				}
			} else {
				stop = size
				lineLen = stop - pos
			}
			line, err := mrb.StrByteSubseq(sv, pos, lineLen)
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.AryPush(lines, line)
			pos = stop
			n++
		}
		_ = mrb.IVSet(self, symPos, mrb.FixnumValue(pos))
		if n > 0 {
			lineno := mrb.IVGet(self, symLineno).Int()
			_ = mrb.IVSet(self, symLineno, mrb.FixnumValue(lineno+n))
		}
		return lines
	}, mrb.ArgsReq(1))
}
