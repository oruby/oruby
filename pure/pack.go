package pure

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"math"
	"math/big"
	"math/bits"
	"runtime"
	"strings"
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

func packToBigInt(mrb *MrbState, v Value) (*big.Int, error) {
	if v.IsInt() {
		return big.NewInt(v.Int()), nil
	}
	if v.Type() == MrbTTBigInt {
		return new(big.Int).Set(IntegerBig(v)), nil
	}
	iv, err := mrb.convertType(v, MrbTTInteger, "Integer", "to_int")
	if err != nil {
		return nil, err
	}
	if iv.Type() == MrbTTBigInt {
		return new(big.Int).Set(IntegerBig(iv)), nil
	}
	return big.NewInt(iv.Int()), nil
}

func packToFloat64(mrb *MrbState, v Value) (float64, error) {
	if v.IsFloat() {
		return v.Float(), nil
	}
	if v.IsInt() {
		return float64(v.Int()), nil
	}
	if v.Type() == MrbTTBigInt {
		f, _ := new(big.Float).SetInt(IntegerBig(v)).Float64()
		return f, nil
	}
	if mrb.IsKindOf(v, mrb.numericClass) {
		fv, err := mrb.Funcall(v, "to_f")
		if err != nil {
			return 0, err
		}
		if fv.IsFloat() {
			return fv.Float(), nil
		}
	}
	return 0, mrb.errorf(mrb.typeError, "can't convert %s into Float", mrb.typeNameForError(v))
}

// packAlignment reads the number of @!n and x!n at fmtStr[i:]: the output or
// the position goes on to a multiple of it.
func packAlignment(mrb *MrbState, fmtStr string, i int) (n, next int, err error) {
	if i >= len(fmtStr) {
		return 0, i, mrb.errorf(mrb.argumentError, "missing alignment")
	}
	if c := fmtStr[i]; c < '0' || c > '9' {
		return 0, i, mrb.errorf(mrb.argumentError, "unknown alignment directive '%c' in '%s'", c, fmtStr)
	}
	for ; i < len(fmtStr) && fmtStr[i] >= '0' && fmtStr[i] <= '9'; i++ {
		if n = n*10 + int(fmtStr[i]-'0'); n > math.MaxInt32 {
			return 0, i, mrb.errorf(mrb.rangeError, "pack length too big")
		}
	}
	if n == 0 {
		return 0, i, mrb.errorf(mrb.rangeError, "invalid alignment")
	}
	return n, i, nil
}

// packUTF8Char appends the bytes of character c as pack's U writes them: up to
// 0x7fffffff, surrogates too. Port of: pack.c rb_uv_to_utf8.
func packUTF8Char(out []byte, c uint32) []byte {
	if c < 0x80 {
		return append(out, byte(c))
	}
	n, lim := 2, uint32(0x800)
	for n < 6 && c >= lim {
		n++
		lim <<= 5
	}
	out = append(out, byte(uint16(0xff00)>>n)|byte(c>>(6*(n-1))))
	for k := n - 2; k >= 0; k-- {
		out = append(out, 0x80|byte(c>>(6*k))&0x3f)
	}
	return out
}

// unpackUTF8Char is the character at the start of b and its length.
// Port of: pack.c utf8_to_uv.
func unpackUTF8Char(mrb *MrbState, b []byte) (uint32, int, error) {
	c := b[0]
	if c < 0x80 {
		return uint32(c), 1, nil
	}
	n := bits.LeadingZeros8(^c)
	if n < 2 || n > 6 {
		return 0, 0, mrb.errorf(mrb.argumentError, "malformed UTF-8 character")
	}
	if n > len(b) {
		return 0, 0, mrb.errorf(mrb.argumentError, "malformed UTF-8 character (expected %d bytes, given %d bytes)", n, len(b))
	}
	v := uint32(c) & (0x7f >> n)
	for _, x := range b[1:n] {
		if x&0xc0 != 0x80 {
			return 0, 0, mrb.errorf(mrb.argumentError, "malformed UTF-8 character")
		}
		v = v<<6 | uint32(x&0x3f)
	}
	if v < [...]uint32{2: 0x80, 3: 0x800, 4: 0x10000, 5: 0x200000, 6: 0x4000000}[n] {
		return 0, 0, mrb.errorf(mrb.argumentError, "redundant UTF-8 sequence")
	}
	return v, n, nil
}

// unpackUU decodes the uuencoded lines at the start of b, used bytes of it.
// Port of: pack.c pack_unpack_internal ('u').
func unpackUU(b []byte) (dec []byte, used int) {
	i, limit := 0, len(b)*3/4
	in := func() bool { return i < len(b) && b[i] >= ' ' && b[i] < 'a' }
	next := func() byte {
		if !in() {
			return 0
		}
		i++
		return (b[i-1] - ' ') & 0x3f
	}
	for in() && b[i] != ' ' {
		n := min(int(next()), limit-len(dec))
		for n > 0 {
			c0, c1, c2, c3 := next(), next(), next(), next()
			hunk := [3]byte{c0<<2 | c1>>4, c1<<4 | c2>>2, c2<<6 | c3}
			dec = append(dec, hunk[:min(n, 3)]...)
			n -= 3
		}
		if i < len(b) && b[i] != '\r' && b[i] != '\n' {
			i++ // a checksum
		}
		if i < len(b) && b[i] == '\r' {
			i++
		}
		if i < len(b) && b[i] == '\n' {
			i++
		}
	}
	return dec, i
}

// unpackBase64 decodes b as 'm' does where it is not plain base64: other
// characters are skipped, and it ends at a '='; used bytes of b.
// Port of: pack.c pack_unpack_internal ('m').
func unpackBase64(b []byte) (dec []byte, used int) {
	val := func(c byte) int {
		return strings.IndexByte("ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/", c)
	}
	i := 0
	for {
		var q [4]int
		k := 0
		for k < 4 {
			for i < len(b) && val(b[i]) < 0 && (k < 2 || b[i] != '=') {
				i++
			}
			if i >= len(b) || b[i] == '=' {
				break
			}
			q[k] = val(b[i])
			i++
			k++
		}
		hunk := [3]byte{byte(q[0]<<2 | q[1]>>4), byte(q[1]<<4 | q[2]>>2), byte(q[2]<<6 | q[3])}
		dec = append(dec, hunk[:max(k-1, 0)]...)
		if k < 4 {
			return dec, i
		}
	}
}

func packAllowsModifiers(ch byte) bool {
	switch ch {
	case 's', 'S', 'i', 'I', 'l', 'L', 'q', 'Q', 'j', 'J':
		return true
	}
	return false
}

func aryPack(mrb *MrbState, self Value) Value {
	fmtV := mrb.GetArgsFirst()
	kw := mrb.GetArgsKw()
	fmtSV, err := mrb.convertType(fmtV, MrbTTString, "String", "to_str")
	if err != nil {
		return mrb.RaiseError(err)
	}
	fmtStr := fmtSV.String()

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
			out = append([]byte(nil), buf.bytes()...)
		}
	}

	elems := self.ary() // #to_int, #to_str may change it
	idx := 0
	nextElem := func() (Value, bool) {
		if idx >= elems.len() {
			return nilValue, false
		}
		v := elems.at(idx)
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
		if (ch == '@' || ch == 'x') && i < len(fmtStr) && fmtStr[i] == '!' {
			n, next, err := packAlignment(mrb, fmtStr, i+1)
			if err != nil {
				return mrb.RaiseError(err)
			}
			i = next
			for len(out)%n != 0 {
				out = append(out, 0)
			}
			continue
		}
		seenLE, seenBE := false, false
		var firstMod byte
		for i < len(fmtStr) {
			m := fmtStr[i]
			if m == '<' {
				le = true
				explicitEndian = true
				seenLE = true
				if firstMod == 0 {
					firstMod = m
				}
				i++
			} else if m == '>' {
				le = false
				explicitEndian = true
				seenBE = true
				if firstMod == 0 {
					firstMod = m
				}
				i++
			} else if m == '!' || m == '_' {
				nativeSize = true
				if firstMod == 0 {
					firstMod = m
				}
				i++
			} else {
				break
			}
		}
		if firstMod != 0 {
			if !packAllowsModifiers(ch) {
				return mrb.Raisef(mrb.argumentError, "'%c' allowed only after types sSiIlLqQjJ", firstMod)
			}
			if seenLE && seenBE {
				return mrb.Raise(mrb.rangeError, "Can't use both '<' and '>'")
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
				d := int(fmtStr[i] - '0')
				if count > (math.MaxInt-d)/10 {
					return mrb.Raise(mrb.rangeError, "pack length too big")
				}
				count = count*10 + d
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
			if hasCount && !star {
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
				n = elems.len() - idx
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
				n = elems.len() - idx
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
				n = elems.len() - idx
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
				n = elems.len() - idx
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
				n = elems.len() - idx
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
				n = elems.len() - idx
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
				n = elems.len() - idx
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
				b = sv.str().bytes()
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
				n = elems.len() - idx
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
				if iv < 0 || iv > math.MaxInt32 {
					return mrb.Raise(mrb.rangeError, "pack(U): value out of range")
				}
				out = packUTF8Char(out, uint32(iv))
			}
		case 'H', 'h':
			v, ok := nextElem()
			if !ok {
				return mrb.Raise(mrb.argumentError, "too few arguments")
			}
			var s string
			if !v.IsNil() {
				sv, err := mrb.convertType(v, MrbTTString, "String", "to_str")
				if err != nil {
					return mrb.RaiseError(err)
				}
				s = sv.String()
			}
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
		case 'b', 'B':
			v, ok := nextElem()
			if !ok {
				return mrb.Raise(mrb.argumentError, "too few arguments")
			}
			var s string
			if !v.IsNil() {
				sv, err := mrb.convertType(v, MrbTTString, "String", "to_str")
				if err != nil {
					return mrb.RaiseError(err)
				}
				s = sv.String()
			}
			n := count
			if star {
				n = len(s)
			}
			pad := 0
			if n > len(s) {
				// pack.c's own count of the NULs for bits that are not there
				pad, n = (n-len(s)+1)/2, len(s)
			}
			byteCount := (n + 7) / 8
			for bi := 0; bi < byteCount; bi++ {
				var by byte
				for bit := 0; bit < 8; bit++ {
					pos := bi*8 + bit
					if pos >= n || pos >= len(s) {
						break
					}
					if s[pos]&1 != 0 {
						if ch == 'B' {
							by |= 1 << uint(7-bit)
						} else {
							by |= 1 << uint(bit)
						}
					}
				}
				out = append(out, by)
			}
			out = append(out, make([]byte, pad)...)
		case 'u':
			v, ok := nextElem()
			if !ok {
				return mrb.Raise(mrb.argumentError, "too few arguments")
			}
			sv, err := mrb.convertType(v, MrbTTString, "String", "to_str")
			if err != nil {
				return mrb.RaiseError(err)
			}
			src := sv.str().bytes()
			lineLen := 45
			if hasCount && count > 2 {
				if count > 63 {
					lineLen = 63
				} else {
					lineLen = (count / 3) * 3
					if lineLen == 0 {
						lineLen = 3
					}
				}
			}
			uuChar := func(v byte) byte {
				v &= 0x3f
				if v == 0 {
					return '`'
				}
				return v + 32
			}
			for off := 0; off < len(src); off += lineLen {
				end := off + lineLen
				if end > len(src) {
					end = len(src)
				}
				chunk := src[off:end]
				out = append(out, uuChar(byte(len(chunk))))
				for j := 0; j < len(chunk); j += 3 {
					var b0, b1, b2 byte
					b0 = chunk[j]
					if j+1 < len(chunk) {
						b1 = chunk[j+1]
					}
					if j+2 < len(chunk) {
						b2 = chunk[j+2]
					}
					out = append(out,
						uuChar(b0>>2),
						uuChar(((b0&0x03)<<4)|(b1>>4)),
						uuChar(((b1&0x0f)<<2)|(b2>>6)),
						uuChar(b2&0x3f),
					)
				}
				out = append(out, '\n')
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
			enc := base64.StdEncoding.EncodeToString(sv.str().bytes())
			if hasCount && count == 0 {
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
				n = elems.len() - idx
			}
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				bi, err := packToBigInt(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if bi.Sign() < 0 {
					return mrb.Raise(mrb.argumentError, "can't compress negative numbers")
				}
				if bi.IsUint64() {
					u := bi.Uint64()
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
				} else {
					var rev []byte
					tmp := new(big.Int).Set(bi)
					mask := big.NewInt(0x7f)
					rem := new(big.Int)
					rev = append(rev, byte(rem.And(tmp, mask).Uint64()))
					tmp.Rsh(tmp, 7)
					for tmp.Sign() > 0 {
						rev = append(rev, byte(rem.And(tmp, mask).Uint64())|0x80)
						tmp.Rsh(tmp, 7)
					}
					for j := len(rev) - 1; j >= 0; j-- {
						out = append(out, rev[j])
					}
				}
			}
		case 'R':
			n := count
			if star {
				n = elems.len() - idx
			}
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				bi, err := packToBigInt(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				if bi.Sign() < 0 {
					return mrb.Raise(mrb.argumentError, "can't encode negative numbers in ULEB128")
				}
				if bi.IsUint64() {
					u := bi.Uint64()
					for {
						by := byte(u & 0x7f)
						u >>= 7
						if u != 0 {
							by |= 0x80
						}
						out = append(out, by)
						if u == 0 {
							break
						}
					}
				} else {
					tmp := new(big.Int).Set(bi)
					mask := big.NewInt(0x7f)
					rem := new(big.Int)
					for {
						by := byte(rem.And(tmp, mask).Uint64())
						tmp.Rsh(tmp, 7)
						if tmp.Sign() > 0 {
							by |= 0x80
						}
						out = append(out, by)
						if tmp.Sign() == 0 {
							break
						}
					}
				}
			}
		case 'r':
			n := count
			if star {
				n = elems.len() - idx
			}
			for k := 0; k < n; k++ {
				v, ok := nextElem()
				if !ok {
					return mrb.Raise(mrb.argumentError, "too few arguments")
				}
				bi, err := packToBigInt(mrb, v)
				if err != nil {
					return mrb.RaiseError(err)
				}
				tmp := new(big.Int).Set(bi)
				mask := big.NewInt(0x7f)
				rem := new(big.Int)
				minusOne := big.NewInt(-1)
				for {
					by := byte(rem.And(tmp, mask).Uint64())
					tmp.Rsh(tmp, 7)
					done := (tmp.Sign() == 0 && (by&0x40) == 0) || (tmp.Cmp(minusOne) == 0 && (by&0x40) != 0)
					if !done {
						by |= 0x80
					}
					out = append(out, by)
					if done {
						break
					}
				}
			}
		default:
			return mrb.Raisef(mrb.argumentError, "unknown pack directive '%c' in '%s'", ch, fmtStr)
		}
	}

	if buf != nil {
		mrb.strSetOwned(buf, out)
		if encInfo != packBinary {
			buf.flags &^= strEncodingMask
		}
		return buf.Value()
	}
	res := mrb.StrNewOwned(out)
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
	case b >= 'g' && b <= 'z' || b >= 'G' && b <= 'Z':
		return (b&15 + 9) & 15 // pack.c takes any character
	default:
		return b & 15
	}
}

func strUnpack(mrb *MrbState, self Value) Value {
	v := unpackImpl(mrb, self, false)
	blk := mrb.GetArgsBlock()
	if mrb.exc != nil || blk.IsNil() {
		return v
	}
	for _, x := range v.ary().live() {
		if _, ok := mrb.yieldOrRaise(blk, x); !ok {
			return nilValue
		}
	}
	return nilValue
}

func strUnpack1(mrb *MrbState, self Value) Value {
	return unpackImpl(mrb, self, true)
}

func unpackImpl(mrb *MrbState, self Value, first bool) Value {
	fmtV := mrb.GetArgsFirst()
	kw := mrb.GetArgsKw()
	fmtSV, err := mrb.convertType(fmtV, MrbTTString, "String", "to_str")
	if err != nil {
		return mrb.RaiseError(err)
	}
	fmtStr := fmtSV.String()

	b := self.str().bytes()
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

	base := pos
	var out []Value
	push := func(v Value) {
		if first && v.IsNil() {
			return // unpack1 goes on past what is missing
		}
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
		if (ch == '@' || ch == 'x') && i < len(fmtStr) && fmtStr[i] == '!' {
			n, next, err := packAlignment(mrb, fmtStr, i+1)
			if err != nil {
				return mrb.RaiseError(err)
			}
			i = next
			rel := pos
			if ch == 'x' {
				rel -= base
			}
			if pad := (n - rel%n) % n; pad > len(b)-pos {
				return mrb.Raisef(mrb.argumentError, "%c outside of string", ch)
			} else {
				pos += pad
			}
			continue
		}
		seenLE, seenBE := false, false
		var firstMod byte
		for i < len(fmtStr) {
			m := fmtStr[i]
			if m == '<' {
				le = true
				explicitEndian = true
				seenLE = true
				if firstMod == 0 {
					firstMod = m
				}
				i++
			} else if m == '>' {
				le = false
				explicitEndian = true
				seenBE = true
				if firstMod == 0 {
					firstMod = m
				}
				i++
			} else if m == '!' || m == '_' {
				nativeSize = true
				if firstMod == 0 {
					firstMod = m
				}
				i++
			} else {
				break
			}
		}
		if firstMod != 0 {
			if !packAllowsModifiers(ch) {
				return mrb.Raisef(mrb.argumentError, "'%c' allowed only after types sSiIlLqQjJ", firstMod)
			}
			if seenLE && seenBE {
				return mrb.Raise(mrb.rangeError, "Can't use both '<' and '>'")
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
				d := int(fmtStr[i] - '0')
				if count > (math.MaxInt-d)/10 {
					return mrb.Raise(mrb.rangeError, "pack length too big")
				}
				count = count*10 + d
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
			if star {
				target = len(b) - pos
			} else if hasCount {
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
			if n > len(b)-pos {
				return mrb.Raise(mrb.argumentError, "x outside of string")
			}
			pos += n
		case 'X':
			n := count
			if star {
				n = len(b) - pos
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
				r, sz, err := unpackUTF8Char(mrb, b[pos:])
				if err != nil {
					return mrb.RaiseError(err)
				}
				push(IntValue(int64(r)))
				if first {
					return out[0]
				}
				pos += sz
			}
		case 'm':
			var dec []byte
			if hasCount && count == 0 {
				// strict: no line ends, all the padding
				var err error
				if dec, err = base64.StdEncoding.Strict().DecodeString(string(b[pos:])); err != nil || bytes.ContainsAny(b[pos:], "\r\n") {
					return mrb.Raise(mrb.argumentError, "invalid base64")
				}
				pos = len(b)
			} else {
				dec = make([]byte, base64.StdEncoding.DecodedLen(len(b)-pos))
				n, err := base64.StdEncoding.Decode(dec, b[pos:])
				if dec = dec[:n]; err == nil {
					pos = len(b)
				} else {
					dec, n = unpackBase64(b[pos:])
					pos += n
				}
			}
			s := mrb.StrNewBytes(dec)
			s.basic().flags |= strFlagBinary
			push(s)
		case 'M':
			dec, rest := qpDecode(b[pos:])
			pos = len(b)
			sv := mrb.StrNewBytes(append(dec, rest...))
			sv.basic().flags |= strFlagBinary
			push(sv)
		case 'b', 'B':
			avail := (len(b) - pos) * 8
			n := count
			if star || n > avail {
				n = avail
			}
			buf := make([]byte, n)
			for k := 0; k < n; k++ {
				by := b[pos+k/8]
				var bit byte
				if ch == 'B' {
					bit = (by >> uint(7-(k&7))) & 1
				} else {
					bit = (by >> uint(k&7)) & 1
				}
				buf[k] = '0' + bit
			}
			pos += (n + 7) / 8
			push(mrb.StrNewBytes(buf))
		case 'u':
			dec, used := unpackUU(b[pos:])
			pos += used
			sv := mrb.StrNewBytes(dec)
			sv.basic().flags |= strFlagBinary
			push(sv)
		case 'w', 'R', 'r':
			// BER, ULEB128, SLEB128; one cut off by the end is missing
			k := 0
			for ; (star || k < count) && pos < len(b); k++ {
				end := pos
				for end < len(b) && b[end]&0x80 != 0 {
					end++
				}
				if end == len(b) {
					pos = end
					break
				}
				raw := b[pos : end+1]
				pos = end + 1
				acc := new(big.Int)
				part := new(big.Int)
				for m := range raw {
					x := raw[m]
					if ch != 'w' {
						x = raw[len(raw)-1-m] // the lowest first
					}
					acc.Or(acc.Lsh(acc, 7), part.SetInt64(int64(x&0x7f)))
				}
				if ch == 'r' && raw[len(raw)-1]&0x40 != 0 {
					acc.Sub(acc, part.Lsh(big.NewInt(1), uint(7*len(raw))))
				}
				push(mrb.bigValue(acc))
			}
			if ch != 'w' && !star {
				if first && k < count && len(out) == 0 {
					return nilValue
				}
				for ; k < count; k++ {
					push(nilValue)
				}
			}
		case '^':
			push(mrb.IntValue(int64(pos)))
		default:
			return mrb.Raisef(mrb.argumentError, "unknown unpack directive '%c' in '%s'", ch, fmtStr)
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
