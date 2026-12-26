package pure

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"math"
	"math/big"
	"runtime"
	"unicode/utf8"
	"unsafe"
)

func (mrb *MrbState) initPack() {
	mrb.DefineMethodV(mrb.arrayClass, "pack", aryPack, ArgsReq(1)|ArgsKey(1, false))
	mrb.DefineMethodV(mrb.stringClass, "unpack", strUnpack, ArgsReq(1)|ArgsKey(1, false))
	mrb.DefineMethodV(mrb.stringClass, "unpack1", strUnpack1, ArgsReq(1)|ArgsKey(1, false))
}

func packToInt64(mrb *MrbState, v Value) (int64, error) {
	if v.IsInt() {
		return v.Int(), nil
	}
	if v.Type() == MrbTTBigInt {
		return int64(bigToUint64(IntegerBig(v))), nil
	}
	iv, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
	if err != nil {
		return 0, err
	}
	if iv.Type() == MrbTTBigInt {
		return int64(bigToUint64(IntegerBig(iv))), nil
	}
	return iv.Int(), nil
}

var packMask64 = new(big.Int).SetUint64(^uint64(0))

func bigToUint64(bi *big.Int) uint64 {
	if bi == nil {
		return 0
	}
	return new(big.Int).And(bi, packMask64).Uint64()
}

const packPtrSize = int(unsafe.Sizeof(uintptr(0)))

// packLongSize is C's sizeof(long): 8 on 64-bit Unix (LP64), 4 on Windows
// (LLP64) and 32-bit platforms (ILP32).
var packLongSize = func() int {
	if packPtrSize == 8 && runtime.GOOS != "windows" {
		return 8
	}
	return 4
}()

func packToFloat64(mrb *MrbState, v Value) (float64, error) {
	if v.IsFloat() {
		return v.Float(), nil
	}
	if v.IsInt() {
		return float64(v.Int()), nil
	}
	fv, err := mrb.convertType(v, MrbTTFloat, "Float", "to_f")
	if err != nil {
		return 0, err
	}
	return fv.Float(), nil
}

func aryPack(mrb *MrbState, self Value) Value {
	fmtV := mrb.GetArgsFirst()
	kw := mrb.GetArgsKw()
	fmtStr := fmtV.String()

	var buf *RString
	var out []byte
	if !kw.IsNil() && kw.Type() == MrbTTHash {
		if bv := mrb.HashGet(kw, SymbolValue(mrb.Intern("buffer"))); !bv.IsNil() {
			if bv.Type() != MrbTTString {
				return mrb.Raise(mrb.typeError, "buffer must be String")
			}
			if err := mrb.CheckFrozen(bv); err != nil {
				return mrb.RaiseError(err)
			}
			buf = bv.str()
			out = append([]byte(nil), buf.b...)
		}
	}

	elems := self.ary().a
	idx := 0
	nextElem := func() (Value, bool) {
		if idx >= len(elems) {
			return nilValue, false
		}
		v := elems[idx]
		idx++
		return v, true
	}

	// the result's encoding (enc_info of pack.c): US-ASCII while there is
	// only base64 and the like, UTF-8 when a U comes first, else binary
	const (
		packASCII = iota
		packUTF8
		packBinary
	)
	encInfo := packASCII

	for i := 0; i < len(fmtStr); {
		ch := fmtStr[i]
		i++
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\v' || ch == '\f' {
			continue
		}
		if ch == '#' {
			for i < len(fmtStr) && fmtStr[i] != '\n' {
				i++
			}
			continue
		}
		switch ch {
		case 'U':
			if encInfo == packASCII {
				encInfo = packUTF8
			}
		case 'm', 'M', 'u':
		default:
			encInfo = packBinary
		}

		// Parse modifiers (<, >, !, _)
		le := nativeLittleEndian
		explicitEndian := false
		nativeSize := false
		for i < len(fmtStr) {
			m := fmtStr[i]
			if m == '<' {
				le = true
				explicitEndian = true
				i++
			} else if m == '>' {
				le = false
				explicitEndian = true
				i++
			} else if m == '!' || m == '_' {
				nativeSize = true
				i++
			} else {
				break
			}
		}

		// Parse count or *
		hasCount := false
		star := false
		count := 1
		if i < len(fmtStr) && fmtStr[i] == '*' {
			star = true
			hasCount = true
			i++
		} else if i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9' {
			hasCount = true
			count = 0
			for i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9' {
				count = count*10 + int(fmtStr[i]-'0')
				i++
			}
		}

		var order binary.ByteOrder = binary.BigEndian
		if le {
			order = binary.LittleEndian
		}

		switch ch {
		case '@':
			pos := 0
			if hasCount {
				pos = count
			}
			if pos < len(out) {
				out = out[:pos]
			} else {
				for len(out) < pos {
					out = append(out, 0)
				}
			}
		case 'x':
			n := count
			if star {
				n = 0
			}
			for k := 0; k < n; k++ {
				out = append(out, 0)
			}
		case 'X':
			n := count
			if star {
				n = len(out)
			}
			if n > len(out) {
				return mrb.Raise(mrb.argumentError, "X outside of string")
			}
			out = out[:len(out)-n]
		case 'c', 'C':
			n := count
			if star {
				n = len(elems) - idx
			}
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				iv, err := packToInt64(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				out = append(out, byte(iv))
			}
		case 's', 'S', 'v', 'n':
			if ch == 'v' && !explicitEndian {
				order = binary.LittleEndian
			} else if ch == 'n' && !explicitEndian {
				order = binary.BigEndian
			}
			n := count
			if star {
				n = len(elems) - idx
			}
			var tmp [2]byte
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				iv, err := packToInt64(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				order.PutUint16(tmp[:], uint16(iv))
				out = append(out, tmp[:]...)
			}
		case 'i', 'I', 'l', 'L', 'V', 'N':
			if ch == 'V' && !explicitEndian {
				order = binary.LittleEndian
			} else if ch == 'N' && !explicitEndian {
				order = binary.BigEndian
			}
			n := count
			if star {
				n = len(elems) - idx
			}
			long64 := (ch == 'l' || ch == 'L') && nativeSize && packLongSize == 8
			var tmp [8]byte
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				iv, err := packToInt64(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if long64 {
					order.PutUint64(tmp[:8], uint64(iv))
					out = append(out, tmp[:8]...)
				} else {
					order.PutUint32(tmp[:4], uint32(iv))
					out = append(out, tmp[:4]...)
				}
			}
		case 'q', 'Q':
			n := count
			if star {
				n = len(elems) - idx
			}
			var tmp [8]byte
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				iv, err := packToInt64(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				order.PutUint64(tmp[:], uint64(iv))
				out = append(out, tmp[:]...)
			}
		case 'j', 'J':
			n := count
			if star {
				n = len(elems) - idx
			}
			var tmp [8]byte
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				iv, err := packToInt64(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if packPtrSize == 4 {
					order.PutUint32(tmp[:4], uint32(iv))
					out = append(out, tmp[:4]...)
				} else {
					order.PutUint64(tmp[:8], uint64(iv))
					out = append(out, tmp[:8]...)
				}
			}
		case 'e', 'f', 'F', 'g':
			if ch == 'e' && !explicitEndian {
				order = binary.LittleEndian
			} else if ch == 'g' && !explicitEndian {
				order = binary.BigEndian
			}
			n := count
			if star {
				n = len(elems) - idx
			}
			var tmp [4]byte
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				fv, err := packToFloat64(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				order.PutUint32(tmp[:], math.Float32bits(float32(fv)))
				out = append(out, tmp[:]...)
			}
		case 'E', 'd', 'D', 'G':
			if ch == 'E' && !explicitEndian {
				order = binary.LittleEndian
			} else if ch == 'G' && !explicitEndian {
				order = binary.BigEndian
			}
			n := count
			if star {
				n = len(elems) - idx
			}
			var tmp [8]byte
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				fv, err := packToFloat64(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				order.PutUint64(tmp[:], math.Float64bits(fv))
				out = append(out, tmp[:]...)
			}
		case 'a', 'A', 'Z':
			v, ok := nextElem()
			if !ok {
				return mrb.Raise(mrb.argumentError, "too few arguments")
			}
			var b []byte
			if !v.IsNil() {
				sv, err := mrb.convertType(v, MrbTTString, "String", "to_str")
				if err != nil {
					return mrb.RaiseError(err)
				}
				b = sv.str().b
			}
			n := count
			if star {
				n = len(b)
				if ch == 'Z' {
					n++
				}
			}
			pad := byte(0)
			if ch == 'A' {
				pad = ' '
			}
			if len(b) >= n {
				out = append(out, b[:n]...)
			} else {
				out = append(out, b...)
				for k := len(b); k < n; k++ {
					out = append(out, pad)
				}
			}
		case 'U':
			n := count
			if star {
				n = len(elems) - idx
			}
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				iv, err := packToInt64(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				out = utf8.AppendRune(out, rune(iv))
			}
		case 'H', 'h':
			v, ok := nextElem()
			if !ok {
				return mrb.Raise(mrb.argumentError, "too few arguments")
			}
			sv, err := mrb.convertType(v, MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			s := sv.String()
			n := count
			if star {
				n = len(s)
			}
			if n > len(s) {
				n = len(s)
			}
			for k := 0; k < n; k += 2 {
				hi := hexVal(s[k])
				lo := byte(0)
				if k+1 < n {
					lo = hexVal(s[k+1])
				}
				if ch == 'H' {
					out = append(out, (hi<<4)|lo)
				} else {
					out = append(out, (lo<<4)|hi)
				}
			}
		case 'm':
			v, ok := nextElem()
			if !ok {
				return mrb.Raise(mrb.argumentError, "too few arguments")
			}
			sv, err := mrb.convertType(v, MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			enc := base64.StdEncoding.EncodeToString(sv.str().b)
			if count == 0 {
				out = append(out, enc...)
			} else {
				lineLen := 45
				if hasCount && count > 2 {
					lineLen = (count / 3) * 3
					if lineLen == 0 {
						lineLen = 3
					}
				}
				chunkChars := (lineLen / 3) * 4
				for j := 0; j < len(enc); j += chunkChars {
					end := j + chunkChars
					if end > len(enc) {
						end = len(enc)
					}
					out = append(out, enc[j:end]...)
					out = append(out, '\n')
				}
			}
		case 'M':
			// quoted-printable, lines of at most count (72 for 0 or 1)
			// characters. Port of: pack.c (qpencode) of MRI 4.1.
			v, ok := nextElem()
			if !ok {
				return mrb.Raise(mrb.argumentError, "too few arguments")
			}
			sv, err := mrb.Funcall(v, "to_s")
			if err != nil {
				return mrb.RaiseError(err)
			}
			lineLen := count
			if !hasCount || star || lineLen <= 1 {
				lineLen = 72
			}
			out = qpEncode(out, sv.Bytes(), lineLen)
		case 'w':
			n := count
			if star {
				n = len(elems) - idx
			}
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				iv, err := packToInt64(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				u := uint64(iv)
				var tmp [10]byte
				pos := len(tmp) - 1
				tmp[pos] = byte(u & 0x7f)
				u >>= 7
				for u > 0 {
					pos--
					tmp[pos] = byte(u&0x7f) | 0x80
					u >>= 7
				}
				out = append(out, tmp[pos:]...)
			}
		default:
			return mrb.Raisef(mrb.argumentError, "unknown pack directive '%c'", ch)
		}
	}

	if buf != nil {
		buf.b = out
		buf.flags &^= strFlagShared
		if encInfo != packBinary {
			buf.flags &^= strEncodingMask
		}
		return buf.Value()
	}
	res := mrb.StrNewBytes(out)
	if encInfo == packBinary {
		res.basic().flags |= strFlagBinary
	}
	return res
}

func hexVal(b byte) byte {
	switch {
	case b >= '0' && b <= '9':
		return b - '0'
	case b >= 'a' && b <= 'f':
		return b - 'a' + 10
	case b >= 'A' && b <= 'F':
		return b - 'A' + 10
	default:
		return 0
	}
}

func strUnpack(mrb *MrbState, self Value) Value {
	return unpackImpl(mrb, self, false)
}

func strUnpack1(mrb *MrbState, self Value) Value {
	return unpackImpl(mrb, self, true)
}

func unpackImpl(mrb *MrbState, self Value, first bool) Value {
	fmtV := mrb.GetArgsFirst()
	kw := mrb.GetArgsKw()
	fmtStr := fmtV.String()

	b := self.str().b
	pos := 0
	if !kw.IsNil() && kw.Type() == MrbTTHash {
		if ov := mrb.HashGet(kw, SymbolValue(mrb.Intern("offset"))); !ov.IsNil() {
			iv, err := packToInt64(mrb, ov)
			if err != nil {
				return mrb.RaiseError(err)
			}
			pos = int(iv)
			if pos < 0 || pos > len(b) {
				return mrb.Raisef(mrb.argumentError, "offset %d outside of string", pos)
			}
		}
	}

	var out []Value
	push := func(v Value) {
		out = append(out, v)
	}

	for i := 0; i < len(fmtStr); {
		if first && len(out) > 0 {
			return out[0]
		}
		ch := fmtStr[i]
		i++
		if ch == ' ' || ch == '\t' || ch == '\n' || ch == '\r' || ch == '\v' || ch == '\f' {
			continue
		}
		if ch == '#' {
			for i < len(fmtStr) && fmtStr[i] != '\n' {
				i++
			}
			continue
		}

		le := nativeLittleEndian
		explicitEndian := false
		nativeSize := false
		for i < len(fmtStr) {
			m := fmtStr[i]
			if m == '<' {
				le = true
				explicitEndian = true
				i++
			} else if m == '>' {
				le = false
				explicitEndian = true
				i++
			} else if m == '!' || m == '_' {
				nativeSize = true
				i++
			} else {
				break
			}
		}

		hasCount := false
		star := false
		count := 1
		if i < len(fmtStr) && fmtStr[i] == '*' {
			star = true
			hasCount = true
			i++
		} else if i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9' {
			hasCount = true
			count = 0
			for i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9' {
				count = count*10 + int(fmtStr[i]-'0')
				i++
			}
		}

		var order binary.ByteOrder = binary.BigEndian
		if le {
			order = binary.LittleEndian
		}

		switch ch {
		case '@':
			target := 0
			if hasCount {
				target = count
			}
			if target > len(b) {
				return mrb.Raise(mrb.argumentError, "@ outside of string")
			}
			pos = target
		case 'x':
			n := count
			if star {
				n = len(b) - pos
			}
			if pos+n > len(b) {
				return mrb.Raise(mrb.argumentError, "x outside of string")
			}
			pos += n
		case 'X':
			n := count
			if star {
				n = pos
			}
			if n > pos {
				return mrb.Raise(mrb.argumentError, "X outside of string")
			}
			pos -= n
		case 'c', 'C':
			n := count
			if star {
				n = len(b) - pos
			}
			for k := 0; k < n; k++ {
				if pos >= len(b) {
					push(nilValue)
					continue
				}
				if ch == 'c' {
					push(IntValue(int64(int8(b[pos]))))
				} else {
					push(IntValue(int64(b[pos])))
				}
				pos++
			}
		case 's', 'S', 'v', 'n':
			if ch == 'v' && !explicitEndian {
				order = binary.LittleEndian
			} else if ch == 'n' && !explicitEndian {
				order = binary.BigEndian
			}
			n := count
			if star {
				n = (len(b) - pos) / 2
			}
			for k := 0; k < n; k++ {
				if pos+2 > len(b) {
					push(nilValue)
					continue
				}
				u := order.Uint16(b[pos : pos+2])
				if ch == 's' {
					push(IntValue(int64(int16(u))))
				} else {
					push(IntValue(int64(u)))
				}
				pos += 2
			}
		case 'i', 'I', 'l', 'L', 'V', 'N':
			if ch == 'V' && !explicitEndian {
				order = binary.LittleEndian
			} else if ch == 'N' && !explicitEndian {
				order = binary.BigEndian
			}
			long64 := (ch == 'l' || ch == 'L') && nativeSize && packLongSize == 8
			elemSize := 4
			if long64 {
				elemSize = 8
			}
			n := count
			if star {
				n = (len(b) - pos) / elemSize
			}
			for k := 0; k < n; k++ {
				if pos+elemSize > len(b) {
					push(nilValue)
					continue
				}
				if long64 {
					u := order.Uint64(b[pos : pos+8])
					if ch == 'l' {
						push(mrb.IntValue(int64(u)))
					} else {
						push(mrb.Uint64Value(u))
					}
				} else {
					u := order.Uint32(b[pos : pos+4])
					if ch == 'i' || ch == 'l' {
						push(IntValue(int64(int32(u))))
					} else {
						push(IntValue(int64(u)))
					}
				}
				pos += elemSize
			}
		case 'q', 'Q':
			n := count
			if star {
				n = (len(b) - pos) / 8
			}
			for k := 0; k < n; k++ {
				if pos+8 > len(b) {
					push(nilValue)
					continue
				}
				u := order.Uint64(b[pos : pos+8])
				if ch == 'q' {
					push(mrb.IntValue(int64(u)))
				} else {
					push(mrb.Uint64Value(u))
				}
				pos += 8
			}
		case 'j', 'J':
			n := count
			if star {
				n = (len(b) - pos) / packPtrSize
			}
			for k := 0; k < n; k++ {
				if pos+packPtrSize > len(b) {
					push(nilValue)
					continue
				}
				if packPtrSize == 4 {
					u := order.Uint32(b[pos : pos+4])
					if ch == 'j' {
						push(IntValue(int64(int32(u))))
					} else {
						push(IntValue(int64(u)))
					}
				} else {
					u := order.Uint64(b[pos : pos+8])
					if ch == 'j' {
						push(mrb.IntValue(int64(u)))
					} else {
						push(mrb.Uint64Value(u))
					}
				}
				pos += packPtrSize
			}
		case 'e', 'f', 'F', 'g':
			if ch == 'e' && !explicitEndian {
				order = binary.LittleEndian
			} else if ch == 'g' && !explicitEndian {
				order = binary.BigEndian
			}
			n := count
			if star {
				n = (len(b) - pos) / 4
			}
			for k := 0; k < n; k++ {
				if pos+4 > len(b) {
					push(nilValue)
					continue
				}
				u := order.Uint32(b[pos : pos+4])
				push(FloatValue(float64(math.Float32frombits(u))))
				pos += 4
			}
		case 'E', 'd', 'D', 'G':
			if ch == 'E' && !explicitEndian {
				order = binary.LittleEndian
			} else if ch == 'G' && !explicitEndian {
				order = binary.BigEndian
			}
			n := count
			if star {
				n = (len(b) - pos) / 8
			}
			for k := 0; k < n; k++ {
				if pos+8 > len(b) {
					push(nilValue)
					continue
				}
				u := order.Uint64(b[pos : pos+8])
				push(FloatValue(math.Float64frombits(u)))
				pos += 8
			}
		case 'a', 'A', 'Z':
			n := count
			if star || pos+n > len(b) {
				n = len(b) - pos
			}
			chunk := b[pos : pos+n]
			pos += n
			if ch == 'A' {
				chunk = bytes.TrimRight(chunk, " \x00")
			} else if ch == 'Z' {
				if idx := bytes.IndexByte(chunk, 0); idx >= 0 {
					chunk = chunk[:idx]
				}
			}
			s := mrb.StrNewBytes(chunk)
			s.basic().flags |= strFlagBinary
			push(s)
		case 'H', 'h':
			n := count
			if star {
				n = (len(b) - pos) * 2
			}
			byteLen := (n + 1) / 2
			if pos+byteLen > len(b) {
				byteLen = len(b) - pos
				n = byteLen * 2
			}
			raw := hex.EncodeToString(b[pos : pos+byteLen])
			pos += byteLen
			if ch == 'h' {
				bs := []byte(raw)
				for k := 0; k+1 < len(bs); k += 2 {
					bs[k], bs[k+1] = bs[k+1], bs[k]
				}
				raw = string(bs)
			}
			if len(raw) > n {
				raw = raw[:n]
			}
			push(mrb.StrNew(raw))
		case 'U':
			n := count
			for k := 0; (star || k < n) && pos < len(b); k++ {
				r, sz := utf8.DecodeRune(b[pos:])
				push(IntValue(int64(r)))
				pos += sz
			}
		case 'm':
			cleaned := bytes.Map(func(r rune) rune {
				if r == '\r' || r == '\n' || r == ' ' || r == '\t' {
					return -1
				}
				return r
			}, b[pos:])
			dec, err := base64.StdEncoding.DecodeString(string(cleaned))
			if err != nil {
				dec, _ = base64.RawStdEncoding.DecodeString(string(cleaned))
			}
			pos = len(b)
			s := mrb.StrNewBytes(dec)
			s.basic().flags |= strFlagBinary
			push(s)
		case 'M':
			dec, rest := qpDecode(b[pos:])
			pos = len(b)
			sv := mrb.StrNewBytes(append(dec, rest...))
			sv.basic().flags |= strFlagBinary
			push(sv)
		case 'w':
			n := count
			for k := 0; (star || k < n) && pos < len(b); k++ {
				var acc uint64
				for pos < len(b) {
					by := b[pos]
					pos++
					acc = (acc << 7) | uint64(by&0x7f)
					if by&0x80 == 0 {
						break
					}
				}
				push(IntValue(int64(acc)))
			}
		default:
			return mrb.Raisef(mrb.argumentError, "unknown unpack directive '%c'", ch)
		}
	}
	if first {
		if len(out) > 0 {
			return out[0]
		}
		return nilValue
	}
	return mrb.aryValue(out)
}

var nativeLittleEndian = func() bool {
	var x uint16 = 0x0102
	return *(*byte)(unsafe.Pointer(&x)) == 0x02
}()

// qpEncode appends from as quoted-printable with soft breaks after lineLen
// characters. Port of: pack.c (qpencode) of MRI 4.1.
func qpEncode(out, from []byte, lineLen int) []byte {
	const hex = "0123456789ABCDEF"
	n, prev := 0, -1
	for _, c := range from {
		switch {
		case c > 126 || c < 32 && c != '\n' && c != '\t' || c == '=':
			out = append(out, '=', hex[c>>4], hex[c&0x0f])
			n += 3
			prev = -1
		case c == '\n':
			if prev == ' ' || prev == '\t' {
				out = append(out, '=', c)
			}
			out = append(out, c)
			n = 0
			prev = int(c)
			continue
		default:
			out = append(out, c)
			n++
			prev = int(c)
		}
		if n > lineLen {
			out = append(out, '=', '\n')
			n = 0
			prev = '\n'
		}
	}
	if n > 0 {
		out = append(out, '=', '\n')
	}
	return out
}

// qpDecode reads quoted-printable up to the first malformed escape: the
// decoded bytes and the rest, which unpack keeps as it is. Port of: pack.c
// (pack_unpack_internal, case 'M') of MRI 4.1.
func qpDecode(s []byte) (dec, rest []byte) {
	hexNum := func(c byte) int {
		switch {
		case c >= '0' && c <= '9':
			return int(c - '0')
		case c >= 'a' && c <= 'f':
			return int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			return int(c-'A') + 10
		}
		return -1
	}
	i, ss := 0, 0
	for i < len(s) {
		if s[i] == '=' {
			if i++; i == len(s) {
				break
			}
			if i+1 < len(s) && s[i] == '\r' && s[i+1] == '\n' {
				i++
			}
			if s[i] != '\n' {
				c1 := hexNum(s[i])
				if c1 < 0 {
					break
				}
				if i++; i == len(s) {
					break
				}
				c2 := hexNum(s[i])
				if c2 < 0 {
					break
				}
				dec = append(dec, byte(c1<<4|c2))
			}
		} else {
			dec = append(dec, s[i])
		}
		i++
		ss = i
	}
	return dec, s[ss:]
}
