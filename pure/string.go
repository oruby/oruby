// RString.
// Port of: src/string.c, include/mruby/string.h

package pure

import (
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"unicode/utf8"
	"unsafe"

	"github.com/oruby/oruby/internal/ucd"
)

const (
	strInlineCap = 32
	strSlabShift = 10
	strSlabSize  = 1 << strSlabShift // 1024
	strSlabMask  = strSlabSize - 1
	strSlabIDBit = uint32(1) << 30 // disjoint from objSlabIDBit = 1<<31

	strFlagBinary  = 16
	strFlagShared  = 32
	strFlagSpan    = 1 << 20 // mrb.strSpans knows its characters
	strFlagCRShift = 21
	strFlagCRMask  = 3 << strFlagCRShift
	strCRASCII     = 1 << strFlagCRShift
	strCRValid     = 2 << strFlagCRShift
	strCRBroken    = 3 << strFlagCRShift

	StrASCII  = 1
	StrValid  = 2
	StrBroken = 3
	StrBytes  = 4
)

// StrBinary reports whether s has the binary encoding flag.
func StrBinary(s Value) bool {
	return s.Type() == MrbTTString && s.str().flags&strFlagBinary != 0
}

// StrPlainBinary reports whether s is in BINARY (ASCII-8BIT) itself;
// StrBinary is true of the single-byte encodings too
func StrPlainBinary(s Value) bool {
	return s.Type() == MrbTTString && s.str().flags&strEncodingMask == strFlagBinary
}

// StrEncoded reports whether a String uses byte or Japanese encoding.
func StrEncoded(s Value) bool {
	return s.Type() == MrbTTString && s.str().flags&strEncodingMask != 0
}

// StrCoderange returns the coderange of s (StrASCII, StrValid, StrBroken, or StrBytes).
func (mrb *MrbState) StrCoderange(v Value) int {
	if v.Type() != MrbTTString {
		return StrBytes
	}
	s := v.str()
	if cr := s.flags & strFlagCRMask; cr != 0 {
		switch cr {
		case strCRASCII:
			if s.flags&strEncodingMask&^strFlagUSASCII != 0 {
				return StrBytes
			}
			return StrASCII
		case strCRValid:
			if s.flags&strEncodingMask != 0 {
				return StrBytes
			}
			return StrValid
		default:
			return StrBroken
		}
	}
	b := s.bytes()
	if s.flags&strEncodingMask != 0 {
		if s.flags&strFlagUSASCII != 0 {
			if bytesASCII(b) {
				s.flags |= strCRASCII
				return StrASCII
			}
			s.flags |= strCRBroken
			return StrBroken
		}
		if s.flags&strJapaneseMask != 0 && !japaneseValid(b, s.flags) {
			s.flags |= strCRBroken
			return StrBroken
		}
		s.flags |= strCRValid
		return StrBytes
	}
	switch {
	case bytesASCII(b):
		s.flags |= strCRASCII
		return StrASCII
	case utf8.Valid(b):
		s.flags |= strCRValid
		return StrValid
	}
	s.flags |= strCRBroken
	return StrBroken
}

// RString is a String: mutable bytes plus flags, stored in mrb.strSlabs.
// Exactly 64 bytes with zero Go pointers so Go places every slab in a
// noscan span (0 bytes scanned by Go GC).
// When bufIdx == 0, bytes are inline[:slen] (<= 32 bytes, 0 Go allocs).
// When bufIdx > 0, bytes are mrb.strBufs[bufIdx] (len == slen).
type RString struct {
	RBasic
	slen   uint32
	bufIdx uint32
	inline [strInlineCap]byte
}

func (s *RString) Value() Value { return objValue(&s.RBasic) }

func (s *RString) len() int { return int(s.slen) }

func (s *RString) bytes() []byte {
	if s.bufIdx == 0 {
		return s.inline[:s.slen:s.slen]
	}
	return stateStrBufs[s.val>>52][s.bufIdx]
}

func (s *RString) cap() int {
	if s.bufIdx == 0 {
		return strInlineCap
	}
	return cap(stateStrBufs[s.val>>52][s.bufIdx])
}

func (mrb *MrbState) strAt(id uint32) *RString {
	slot := id &^ strSlabIDBit
	return &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask]
}

func (mrb *MrbState) strBytes(s *RString) []byte {
	if s.bufIdx == 0 {
		return s.inline[:s.slen:s.slen]
	}
	return mrb.strBufs[s.bufIdx]
}

func (mrb *MrbState) allocStrBuf(b []byte) uint32 {
	var idx uint32
	if n := len(mrb.strBufFree); n > 0 {
		idx = mrb.strBufFree[n-1]
		mrb.strBufFree = mrb.strBufFree[:n-1]
		mrb.strBufs[idx] = b
		return idx
	}
	idx = uint32(len(mrb.strBufs))
	mrb.strBufs = append(mrb.strBufs, b)
	stateStrBufs[mrb.stateID] = mrb.strBufs
	return idx
}

// freeStrBuf gives up buffer idx. canReuse keeps the memory for takeStrBuf:
// only for a dead String's, in a collection. A buffer that a living String
// gave up can still be read by a method further up the stack.
func (mrb *MrbState) freeStrBuf(idx uint32, canReuse bool) {
	if idx == 0 || int(idx) >= len(mrb.strBufs) {
		return
	}
	if canReuse {
		buf := mrb.strBufs[idx]
		if cap(buf) > 0 && cap(buf) <= 512 && len(mrb.freeStrBufs) < maxNurseryFreeStrPool {
			mrb.freeStrBufs = append(mrb.freeStrBufs, buf[:0])
		}
	}
	mrb.strBufs[idx] = nil
	mrb.strBufFree = append(mrb.strBufFree, idx)
}

func (mrb *MrbState) takeStrBuf(need int) []byte {
	if need <= 512 && len(mrb.freeStrBufs) > 0 {
		n := len(mrb.freeStrBufs) - 1
		buf := mrb.freeStrBufs[n]
		mrb.freeStrBufs[n] = nil
		mrb.freeStrBufs = mrb.freeStrBufs[:n]
		if cap(buf) >= need {
			return buf[:0]
		}
	}
	if need < 64 {
		need = 64
	}
	return make([]byte, 0, need)
}

func (mrb *MrbState) takeStrSlab() *[strSlabSize]RString {
	if n := len(mrb.freeStrSlabs); n > 0 {
		s := mrb.freeStrSlabs[n-1]
		mrb.freeStrSlabs[n-1] = nil
		mrb.freeStrSlabs = mrb.freeStrSlabs[:n-1]
		return s
	}
	return new([strSlabSize]RString)
}

func (mrb *MrbState) releaseStrSlabs(from int) {
	for i := from; i < len(mrb.strSlabs); i++ {
		if s := mrb.strSlabs[i]; s != nil && s != mrb.noStrSlab && len(mrb.freeStrSlabs) < maxFreeSlabs {
			mrb.freeStrSlabs = append(mrb.freeStrSlabs, s)
		}
	}
	clear(mrb.strSlabs[from:])
	mrb.strSlabs = mrb.strSlabs[:from]
}

func (mrb *MrbState) allocStrWithClass(classID uint32) *RString {
	if allocStatEnabled {
		mrb.allocStatNote(MrbTTString)
	}
	var slot uint32
	if mrb.nurseryStart == 0 {
		if n := len(mrb.strFree); n > 0 {
			slot = mrb.strFree[n-1]
			mrb.strFree = mrb.strFree[:n-1]
		} else {
			slot = mrb.strLen
			mrb.strLen++
			if int(slot>>strSlabShift) >= len(mrb.strSlabs) {
				mrb.strSlabs = append(mrb.strSlabs, mrb.takeStrSlab())
				stateStrSlabs[mrb.stateID] = mrb.strSlabs
			}
		}
	} else if fn := len(mrb.strNurseryFree); fn > 0 {
		slot = mrb.strNurseryFree[fn-1]
		mrb.strNurseryFree = mrb.strNurseryFree[:fn-1]
	} else {
		slot = mrb.strLen
		mrb.strLen++
		if int(slot>>strSlabShift) >= len(mrb.strSlabs) {
			mrb.strSlabs = append(mrb.strSlabs, mrb.takeStrSlab())
			stateStrSlabs[mrb.stateID] = mrb.strSlabs
		}
	}
	id := slot | strSlabIDBit
	s := &mrb.strSlabs[slot>>strSlabShift][slot&strSlabMask]
	v := makeObjValue(mrb.stateID, MrbTTString, id)
	s.tt = MrbTTString
	s.classID = classID
	s.val = v
	mrb.gcArena = append(mrb.gcArena, id)
	mrb.gcLive++
	mrb.gcAllocSinceGC++
	if mrb.gcAllocSinceGC == mrb.gcThreshold && !mrb.gcDisabled {
		mrb.intr.Or(intrGC)
	}
	return s
}

func (mrb *MrbState) allocStr() *RString {
	return mrb.allocStrWithClass(mrb.strClassID)
}

func (mrb *MrbState) strEnsureUnshared(s *RString) {
	s.flags &^= strFlagSpan | strFlagCRMask
	mrb.strUnshare(s)
}

// strAppended takes off what is known of s's characters before add goes to
// its end: an ASCII String stays one with more ASCII.
func strAppended(s *RString, ascii bool) {
	s.flags &^= strFlagSpan
	if !ascii {
		s.flags &^= strFlagCRMask
	}
}

// strDerivedFlags is what a part of s has of s's flags: the encoding, and
// that all is ASCII.
func strDerivedFlags(s *RString) uint32 {
	f := s.flags & strEncodingMask
	if strIsCRASCII(s) {
		f |= strCRASCII
	}
	return f
}

func strIsCRASCII(s *RString) bool { return s.flags&strFlagCRMask == strCRASCII }

// strUnshare gives s a buffer of its own; its bytes stay the same.
func (mrb *MrbState) strUnshare(s *RString) {
	if s.bufIdx != 0 && s.flags&strFlagShared != 0 {
		old := mrb.strBufs[s.bufIdx]
		nb := mrb.takeStrBuf(len(old))
		nb = append(nb, old...)
		mrb.strBufs[s.bufIdx] = nb
		s.flags &^= strFlagShared
	}
}

func (mrb *MrbState) strMutableBytes(s *RString) []byte {
	mrb.strEnsureUnshared(s)
	if s.bufIdx == 0 {
		return s.inline[:s.slen:s.slen]
	}
	return mrb.strBufs[s.bufIdx]
}

func (mrb *MrbState) strSetOwned(s *RString, b []byte) {
	s.flags &^= strFlagSpan | strFlagCRMask
	s.flags &^= strFlagShared
	if len(b) <= strInlineCap {
		copy(s.inline[:], b)
		s.slen = uint32(len(b))
		if s.bufIdx != 0 {
			mrb.freeStrBuf(s.bufIdx, false)
			s.bufIdx = 0
		}
		return
	}
	if s.bufIdx == 0 {
		s.bufIdx = mrb.allocStrBuf(b)
	} else {
		mrb.strBufs[s.bufIdx] = b
	}
	s.slen = uint32(len(b))
}

func (mrb *MrbState) strSetCopy(s *RString, src []byte) {
	s.flags &^= strFlagSpan | strFlagCRMask
	wasShared := s.flags&strFlagShared != 0
	s.flags &^= strFlagShared
	if len(src) <= strInlineCap {
		copy(s.inline[:], src)
		s.slen = uint32(len(src))
		if s.bufIdx != 0 {
			mrb.freeStrBuf(s.bufIdx, false)
			s.bufIdx = 0
		}
		return
	}
	if s.bufIdx == 0 {
		nb := append(mrb.takeStrBuf(len(src)), src...)
		s.bufIdx = mrb.allocStrBuf(nb)
		s.slen = uint32(len(nb))
		return
	}
	cur := mrb.strBufs[s.bufIdx]
	if wasShared || (len(cur) > 0 && len(src) > 0 && &cur[0] == &src[0]) {
		nb := append(mrb.takeStrBuf(len(src)), src...)
		mrb.strBufs[s.bufIdx] = nb
		s.slen = uint32(len(nb))
		return
	}
	if cap(cur) >= len(src) {
		n := copy(cur[:cap(cur)], src)
		mrb.strBufs[s.bufIdx] = cur[:n]
	} else {
		nb := append(mrb.takeStrBuf(len(src)), src...)
		mrb.strBufs[s.bufIdx] = nb
	}
	s.slen = uint32(len(src))
}

func (mrb *MrbState) strSetCopyString(s *RString, src string) {
	s.flags &^= strFlagSpan | strFlagCRMask
	wasShared := s.flags&strFlagShared != 0
	s.flags &^= strFlagShared
	if len(src) <= strInlineCap {
		copy(s.inline[:], src)
		s.slen = uint32(len(src))
		if s.bufIdx != 0 {
			mrb.freeStrBuf(s.bufIdx, false)
			s.bufIdx = 0
		}
		return
	}
	if s.bufIdx == 0 {
		nb := append(mrb.takeStrBuf(len(src)), src...)
		s.bufIdx = mrb.allocStrBuf(nb)
		s.slen = uint32(len(nb))
		return
	}
	cur := mrb.strBufs[s.bufIdx]
	if wasShared || cap(cur) < len(src) {
		nb := append(mrb.takeStrBuf(len(src)), src...)
		mrb.strBufs[s.bufIdx] = nb
	} else {
		n := copy(cur[:cap(cur)], src)
		mrb.strBufs[s.bufIdx] = cur[:n]
	}
	s.slen = uint32(len(src))
}

func (mrb *MrbState) strClear(s *RString) {
	s.flags &^= strFlagSpan | strFlagCRMask
	s.slen = 0
	if s.bufIdx != 0 {
		if s.flags&strFlagShared != 0 {
			s.flags &^= strFlagShared
			mrb.freeStrBuf(s.bufIdx, false)
			s.bufIdx = 0
		} else {
			mrb.strBufs[s.bufIdx] = mrb.strBufs[s.bufIdx][:0]
		}
	}
}

func (mrb *MrbState) strAppendBytes(s *RString, add []byte) {
	strAppended(s, strIsCRASCII(s) && bytesASCII(add))
	if len(add) == 0 {
		return
	}
	if s.bufIdx == 0 {
		n := int(s.slen)
		if n+len(add) <= strInlineCap {
			copy(s.inline[n:], add)
			s.slen = uint32(n + len(add))
			return
		}
		nb := mrb.takeStrBuf(n + len(add))
		nb = append(nb, s.inline[:n]...)
		nb = append(nb, add...)
		s.bufIdx = mrb.allocStrBuf(nb)
		s.slen = uint32(len(nb))
		return
	}
	mrb.strUnshare(s)
	b := append(mrb.strBufs[s.bufIdx], add...)
	mrb.strBufs[s.bufIdx] = b
	s.slen = uint32(len(b))
}

func (mrb *MrbState) strAppendBytesSmart(s *RString, add []byte) {
	strAppended(s, strIsCRASCII(s) && bytesASCII(add))
	if len(add) == 0 {
		return
	}
	if s.bufIdx == 0 {
		n := int(s.slen)
		if n+len(add) <= strInlineCap {
			copy(s.inline[n:], add)
			s.slen = uint32(n + len(add))
			return
		}
		nb := mrb.takeStrBuf(n + len(add))
		nb = append(nb, s.inline[:n]...)
		nb = append(nb, add...)
		s.bufIdx = mrb.allocStrBuf(nb)
		s.slen = uint32(len(nb))
		return
	}
	mrb.strUnshare(s)
	b := appendBytesSmart(mrb.strBufs[s.bufIdx], add)
	mrb.strBufs[s.bufIdx] = b
	s.slen = uint32(len(b))
}

func (mrb *MrbState) strAppendString(s *RString, add string) {
	strAppended(s, strIsCRASCII(s) && bytesASCII(unsafe.Slice(unsafe.StringData(add), len(add))))
	if len(add) == 0 {
		return
	}
	if s.bufIdx == 0 {
		n := int(s.slen)
		if n+len(add) <= strInlineCap {
			copy(s.inline[n:], add)
			s.slen = uint32(n + len(add))
			return
		}
		nb := mrb.takeStrBuf(n + len(add))
		nb = append(nb, s.inline[:n]...)
		nb = append(nb, add...)
		s.bufIdx = mrb.allocStrBuf(nb)
		s.slen = uint32(len(nb))
		return
	}
	mrb.strUnshare(s)
	b := append(mrb.strBufs[s.bufIdx], add...)
	mrb.strBufs[s.bufIdx] = b
	s.slen = uint32(len(b))
}

func (mrb *MrbState) strAppendByte(s *RString, c byte) {
	strAppended(s, strIsCRASCII(s) && c < 0x80)
	if s.bufIdx == 0 {
		n := int(s.slen)
		if n < strInlineCap {
			s.inline[n] = c
			s.slen = uint32(n + 1)
			return
		}
		nb := mrb.takeStrBuf(n + 1)
		nb = append(nb, s.inline[:n]...)
		nb = append(nb, c)
		s.bufIdx = mrb.allocStrBuf(nb)
		s.slen = uint32(len(nb))
		return
	}
	mrb.strUnshare(s)
	b := append(mrb.strBufs[s.bufIdx], c)
	mrb.strBufs[s.bufIdx] = b
	s.slen = uint32(len(b))
}

func (mrb *MrbState) strAppendInt(s *RString, n int64) {
	strAppended(s, strIsCRASCII(s))
	if s.bufIdx == 0 {
		cur := int(s.slen)
		if strInlineCap-cur >= 20 {
			out := strconv.AppendInt(s.inline[cur:cur:strInlineCap], n, 10)
			s.slen = uint32(cur + len(out))
			return
		}
		var tmp [24]byte
		num := strconv.AppendInt(tmp[:0], n, 10)
		if cur+len(num) <= strInlineCap {
			copy(s.inline[cur:], num)
			s.slen = uint32(cur + len(num))
			return
		}
		nb := mrb.takeStrBuf(cur + len(num))
		nb = append(nb, s.inline[:cur]...)
		nb = append(nb, num...)
		s.bufIdx = mrb.allocStrBuf(nb)
		s.slen = uint32(len(nb))
		return
	}
	mrb.strUnshare(s)
	b := strconv.AppendInt(mrb.strBufs[s.bufIdx], n, 10)
	mrb.strBufs[s.bufIdx] = b
	s.slen = uint32(len(b))
}

func (mrb *MrbState) strWriteAt(s *RString, pos int, add []byte) {
	s.flags &^= strFlagSpan | strFlagCRMask
	if pos < 0 {
		return
	}
	end := pos + len(add)
	if s.bufIdx == 0 && end <= strInlineCap {
		cur := int(s.slen)
		if pos > cur {
			clear(s.inline[cur:pos])
		}
		if len(add) > 0 {
			copy(s.inline[pos:], add)
		}
		if end > cur {
			s.slen = uint32(end)
		}
		return
	}
	mrb.strEnsureUnshared(s)
	var b []byte
	if s.bufIdx == 0 {
		b = mrb.takeStrBuf(max(int(s.slen), end))
		b = append(b, s.inline[:s.slen]...)
		s.bufIdx = mrb.allocStrBuf(b)
	} else {
		b = mrb.strBufs[s.bufIdx]
	}
	if gap := pos - len(b); gap > 0 {
		b = append(b, make([]byte, gap)...)
	}
	if len(add) > 0 && len(b) > 0 && &add[0] == &b[0] {
		add = append([]byte(nil), add...)
	}
	if n := copy(b[pos:], add); n < len(add) {
		b = appendBytesSmart(b, add[n:])
	}
	mrb.strBufs[s.bufIdx] = b
	s.slen = uint32(len(b))
}

// StrNew makes a String (mrb_str_new_cstr).
func (mrb *MrbState) StrNew(str string) Value {
	s := mrb.allocStr()
	if len(str) <= strInlineCap {
		copy(s.inline[:], str)
		s.slen = uint32(len(str))
	} else {
		nb := append(mrb.takeStrBuf(len(str)), str...)
		s.bufIdx = mrb.allocStrBuf(nb)
		s.slen = uint32(len(nb))
	}
	return s.val
}

// StrNewFrozen makes a frozen String.
func (mrb *MrbState) StrNewFrozen(s string) Value { return mrb.StrNew(s).Freeze() }

// StrNewUSASCII makes a US-ASCII String.
func (mrb *MrbState) StrNewUSASCII(s string) Value {
	v := mrb.StrNew(s)
	v.str().flags |= strFlagUSASCII
	return v
}

func cloneBytes(src []byte) []byte {
	if len(src) == 0 {
		return nil
	}
	b := make([]byte, len(src))
	copy(b, src)
	return b
}

// StrNewBytes makes a String from a copy of b (mrb_str_new).
func (mrb *MrbState) StrNewBytes(b []byte) Value {
	s := mrb.allocStr()
	if len(b) <= strInlineCap {
		copy(s.inline[:], b)
		s.slen = uint32(len(b))
	} else {
		nb := append(mrb.takeStrBuf(len(b)), b...)
		s.bufIdx = mrb.allocStrBuf(nb)
		s.slen = uint32(len(nb))
	}
	return s.val
}

func (mrb *MrbState) strUminusOK() bool {
	if mrb.stringClass.serial != mrb.strUminusSerial {
		m, _ := mrb.FindMethod(mrb.stringClass, mrb.sym.uminus)
		mrb.strUminusBuiltin = m.special == methodStrUminus
		mrb.strUminusSerial = mrb.stringClass.serial
	}
	return mrb.strUminusBuiltin
}

// fstringLiteral is the state's frozen String for a frozen literal's bytes
// (MRI's fstring table), or false when String#-@ is not the builtin.
func (mrb *MrbState) fstringLiteral(b []byte) (Value, bool) {
	if !mrb.strUminusOK() {
		return nilValue, false
	}
	if v, ok := mrb.fstrings[string(b)]; ok {
		return v, true
	}
	return mrb.fstring(string(b)), true
}

// fstring is the state's one frozen String with content s (MRI's fstring
// table): frozen literals, Symbol#name, Module#name. Only names and
// literals go in, so it stays bounded by the program.
func (mrb *MrbState) fstring(s string) Value {
	if v, ok := mrb.fstrings[s]; ok {
		return v
	}
	if mrb.fstrings == nil {
		mrb.fstrings = make(map[string]Value)
	}
	// a String interned at run time with this content becomes the one
	if v, ok := mrb.weakFstrings[s]; ok {
		delete(mrb.weakFstrings, s)
		mrb.fstrings[s] = v
		mrb.pinNursery(v)
		return v
	}
	v := mrb.StrNew(s)
	v.basic().frozen = true
	mrb.fstrings[s] = v
	mrb.pinNursery(v)
	return v
}

// symString is Symbol#name: fstring of its name, without hashing the bytes.
func (mrb *MrbState) symString(sym MrbSym) Value {
	if int(sym) < len(mrb.symStrs) {
		if v := mrb.symStrs[sym]; v != 0 {
			return v
		}
	}
	v := mrb.fstring(mrb.Name(sym))
	for int(sym) >= len(mrb.symStrs) {
		mrb.symStrs = append(mrb.symStrs, 0)
	}
	mrb.symStrs[sym] = v
	return v
}

// internString is String#-@ of a plain String: the state's one frozen
// String with that content. Literals and names stay in fstrings; other
// strings are held weakly (weakFstrings), so interning strings made at run
// time does not keep them alive.
func (mrb *MrbState) internString(self Value) Value {
	b := self.str().bytes()
	if v, ok := mrb.fstrings[string(b)]; ok { // no copy for a lookup
		return v
	}
	if v, ok := mrb.weakFstrings[string(b)]; ok {
		return v
	}
	key := string(b)
	v := self
	if !self.basic().frozen {
		v = mrb.StrNewBytes(b)
		v.basic().frozen = true
	}
	if mrb.weakFstrings == nil {
		mrb.weakFstrings = make(map[string]Value)
	}
	mrb.weakFstrings[key] = v
	if mrb.nurseryStart != 0 {
		mrb.nurseryWeakFstrings = append(mrb.nurseryWeakFstrings, key)
	}
	return v
}

// StrNewOwned makes a String taking ownership of b without copying.
func (mrb *MrbState) StrNewOwned(b []byte) Value {
	return mrb.strValue(b)
}

// StrNewBinaryOwned makes an ASCII-8BIT String taking ownership of b.
func (mrb *MrbState) StrNewBinaryOwned(b []byte) Value {
	v := mrb.strValue(b)
	v.str().flags |= strFlagBinary
	return v
}

// strValue makes a String owning b.
func (mrb *MrbState) strValue(b []byte) Value {
	s := mrb.allocStr()
	if len(b) <= strInlineCap {
		copy(s.inline[:], b)
		s.slen = uint32(len(b))
	} else {
		s.bufIdx = mrb.allocStrBuf(b)
		s.slen = uint32(len(b))
	}
	return s.val
}

// StrInspect quotes a string as String#inspect does.
func StrInspect(b []byte) string {
	return quoteRubyString(b, false, false)
}

func quoteRubyString(b []byte, dump, binary bool) string {
	var sb strings.Builder
	sb.WriteByte('"')
	for len(b) > 0 {
		r, n := utf8.DecodeRune(b)
		if binary {
			r, n = rune(b[0]), 1
		}
		c := b[0]
		b = b[n:]
		switch r {
		case '"', '\\':
			sb.WriteByte('\\')
			sb.WriteRune(r)
		case '\n':
			sb.WriteString(`\n`)
		case '\t':
			sb.WriteString(`\t`)
		case '\r':
			sb.WriteString(`\r`)
		case '\f':
			sb.WriteString(`\f`)
		case '\v':
			sb.WriteString(`\v`)
		case '\a':
			sb.WriteString(`\a`)
		case '\b':
			sb.WriteString(`\b`)
		case 0x1b:
			sb.WriteString(`\e`)
		case '#':
			if len(b) > 0 && (b[0] == '{' || b[0] == '$' || b[0] == '@') {
				sb.WriteString(`\#`)
			} else {
				sb.WriteByte('#')
			}
		default:
			switch {
			case r == utf8.RuneError && n == 1, binary && c >= 0x80:
				fmt.Fprintf(&sb, "\\x%02X", c)
			case r < 0x20, r == 0x7f:
				if binary || dump {
					fmt.Fprintf(&sb, "\\x%02X", c)
				} else {
					fmt.Fprintf(&sb, "\\u%04X", c)
				}
			case !dump && r > 0x7e && !ucd.Printable(r):
				if r > 0xffff {
					fmt.Fprintf(&sb, "\\u{%X}", r)
				} else {
					fmt.Fprintf(&sb, "\\u%04X", r)
				}
			case dump && r > 0xffff:
				fmt.Fprintf(&sb, "\\u{%X}", r)
			case dump && r > 0x7f:
				fmt.Fprintf(&sb, "\\u%04X", r)
			default:
				sb.WriteRune(r)
			}
		}
	}
	sb.WriteByte('"')
	return sb.String()
}

func (mrb *MrbState) StrCatBytes(s Value, b []byte) Value {
	if s.Type() == MrbTTString {
		mrb.strAppendBytes(mrb.str(s), b)
	}
	return s
}

func (mrb *MrbState) StrCatCstr(s Value, str string) Value {
	if s.Type() == MrbTTString {
		mrb.strAppendString(mrb.str(s), str)
	}
	return s
}

func (mrb *MrbState) StrResize(s Value, n int) Value {
	if s.Type() == MrbTTString {
		rs := mrb.str(s)
		rs.flags &^= strFlagSpan | strFlagCRMask
		cur := int(rs.slen)
		if n == cur {
			return s
		}
		if n < cur {
			if rs.bufIdx == 0 {
				rs.slen = uint32(n)
				return s
			}
			// a shared buffer keeps no room past n, so an append cannot
			// write over the bytes the other String still has
			b := mrb.strBufs[rs.bufIdx]
			if rs.flags&strFlagShared != 0 {
				mrb.strBufs[rs.bufIdx] = b[:n:n]
			} else {
				mrb.strBufs[rs.bufIdx] = b[:n]
			}
			rs.slen = uint32(n)
			return s
		}
		if rs.bufIdx == 0 {
			if n <= strInlineCap {
				clear(rs.inline[cur:n])
				rs.slen = uint32(n)
				return s
			}
			grow := make([]byte, n)
			copy(grow, rs.inline[:cur])
			rs.bufIdx = mrb.allocStrBuf(grow)
			rs.slen = uint32(n)
			return s
		}
		grow := make([]byte, n)
		copy(grow, mrb.strBufs[rs.bufIdx])
		mrb.strBufs[rs.bufIdx] = grow
		rs.flags &^= strFlagShared
		rs.slen = uint32(n)
	}
	return s
}

// pathValue converts a path argument as MRI's rb_get_path does: #to_path
// first (a Pathname), then implicitly to a String.
func (mrb *MrbState) pathValue(v Value) (Value, error) {
	if v.Type() != MrbTTString && mrb.RespondTo(v, mrb.Intern("to_path")) {
		pv, err := mrb.Funcall(v, "to_path")
		if err != nil {
			return nilValue, err
		}
		v = pv
	}
	return mrb.convertType(v, MrbTTString, "String", "to_str")
}

func (mrb *MrbState) FSPath(v Value) (string, error) {
	if v.Type() != MrbTTString && mrb.RespondTo(v, mrb.Intern("to_path")) {
		pv, err := mrb.Funcall(v, "to_path")
		if err != nil {
			return "", err
		}
		v = pv
	}
	sv, err := mrb.convertType(v, MrbTTString, "String", "to_str")
	if err != nil {
		return "", err
	}
	s := sv.String()
	if strings.IndexByte(s, 0) >= 0 {
		return "", EArgumentError("path name contains null byte")
	}
	if runtime.GOOS == "darwin" && strOdd(sv.str()) {
		// MRI's rb_str_encode_ospath: file names are UTF-8 there
		if e := strEncName(sv.str().flags); e != "ASCII-8BIT" && e != "US-ASCII" {
			if u, err := mrb.Funcall(sv, "encode", mrb.StrNew("UTF-8")); err == nil {
				return u.String(), nil
			}
			mrb.exc = nil
		}
	}
	return s, nil
}

// StrSnapshot returns String v's bytes as a Go string the caller may keep
// (a MatchData's subject, $~), without a copy: a String not frozen is
// marked shared, so its next write in place copies first (ensureUnshared)
// and an append, the view ending at len, cannot reach the bytes kept; the
// nursery does not recycle a shared buffer. ok is false for a non-String.
func StrSnapshot(v Value) (string, bool) {
	if v.Type() != MrbTTString {
		return "", false
	}
	rs := v.str()
	if rs.slen == 0 {
		return "", true
	}
	if rs.bufIdx == 0 {
		return string(rs.inline[:rs.slen]), true
	}
	rs.flags |= strFlagShared
	b := rs.bytes()
	return unsafe.String(&b[0], len(b)), true
}

// StrByteSubseq returns length bytes of str from byte offset beg, preserving
// str's encoding. A slice of 256 bytes or more shares storage copy-on-write
// with str; a shorter one is copied, so that appending to str (a scanner
// fed with <<) does not copy all of str after each slice.
func (mrb *MrbState) StrByteSubseq(str MrbValue, beg, length int) (Value, error) {
	v := str.Value()
	if !v.IsString() {
		return nilValue, ETypeError("expected String, got %v", mrb.TypeName(v))
	}
	rs := mrb.str(v)
	b := mrb.strBytes(rs)
	n := len(b)
	if beg < 0 || length < 0 || beg+length > n {
		return nilValue, EIndexError("byte range %d...%d outside string of %d bytes", beg, beg+length, n)
	}
	var out Value
	if length == 0 {
		out = mrb.allocStr().val
		out.basic().flags |= rs.flags & strEncodingMask
		return out, nil
	}
	// Copy short slices so callers that keep appending to str (e.g.
	// StringScanner#<< followed by #scan) do not trigger ensureUnshared on
	// every append. Longer slices share storage copy-on-write (as String#b).
	if length < 256 {
		out = mrb.StrNewBytes(b[beg : beg+length])
		out.basic().flags |= rs.flags & strEncodingMask
		return out, nil
	}
	out = mrb.strValue(b[beg : beg+length : beg+length])
	out.basic().flags |= strFlagShared | strDerivedFlags(rs)
	rs.flags |= strFlagShared
	return out, nil
}
