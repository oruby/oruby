//go:build !oruby_pure

package oruby

// #include "go-mrb.h"
import "C"
import (
	"runtime"
	"unsafe"
)

// RString struct
type RString struct{ RValue }

// RStringPtr struct holds pointer to C API RString struct
type RStringPtr struct{ p *C.struct_RString }

// RStringEmbed embeded string struct
type RStringEmbed struct{ p *C.struct_RStringEmbed }

// Ptr embeds raw mruby C API RString pointer
func (a RString) Ptr() RStringPtr { return RStringPtr{(*C.struct_RString)(C._mrb_ptr(a.v))} }

// MrbStrPtr returns RString from MrbValue interface
func MrbStrPtr(s MrbValue) RStringPtr {
	return RStringPtr{(*C.struct_RString)(C._mrb_ptr(s.Value().v))}
}

// RStringLen Returns string len
func RStringLen(s MrbValue) int { return int(C._RSTRING_LEN(s.Value().v)) }

// C.mrb_str_strlen() never called - it raises on NULL in string, which is fine with Go strings

// RStringCapa Returns string capcaity
func RStringCapa(a MrbValue) int { return int(C._RSTRING_CAPA(a.Value().v)) }

// RStringEnd Returns string end
func RStringEnd(a MrbValue) uintptr { return uintptr(unsafe.Pointer(C._RSTRING_END(a.Value().v))) }

// string flags
const (
	MrbStrNormal   = 0
	MrbStrShared   = 1
	MrbStrFShared  = 2
	MrbStrNofree   = 4
	MrbStrEmbed    = 8
	MrbStrTypeMask = 15

	MrbStrEmbedLenShift = 6
	MrbStrEmbedLenBits  = 5
	MrbStrEmbedLenMask  = ((1 << C.MRB_STR_EMBED_LEN_BITS) - 1) << C.MRB_STR_EMBED_LEN_SHIFT

	MrbStrBinary    = 16
	MrbStrSingeByte = 32
	MrbStrStateMask = 48
)

//func (mrb *MrbState) GCFreeStr(s RString) { C.mrb_gc_free_str(mrb.p, s.Ptr().p) }

// StrModify modify string
func (mrb *MrbState) StrModify(s RString) { C.mrb_str_modify(mrb.p, s.Ptr().p) }

// StrDataPtr is the address of String v's bytes (RSTRING_PTR), made its
// own first (C code may write there, as through pack("p")); 0 for a value
// that is not a String
func (mrb *MrbState) StrDataPtr(v MrbValue) uintptr {
	val := v.Value()
	if val.Type() != MrbTTString {
		return 0
	}
	C.mrb_str_modify(mrb.p, (*C.struct_RString)(C._mrb_ptr(val.v)))
	return uintptr(unsafe.Pointer(C._RSTRING_PTR(val.v)))
}

// StrDataAddr is where String v's bytes are now (RSTRING_PTR), as is; 0
// for a value that is not a String
func StrDataAddr(v MrbValue) uintptr {
	val := v.Value()
	if val.Type() != MrbTTString {
		return 0
	}
	return uintptr(unsafe.Pointer(C._RSTRING_PTR(val.v)))
}

// MrbStrIndex finds the index of a substring in a string
func (mrb *MrbState) MrbStrIndex(str MrbValue, s string, offset int) int {
	cstr := C.CString(s)
	defer C.free(unsafe.Pointer(cstr))
	return int(C.mrb_str_index(mrb.p, str.Value().v, cstr, C.mrb_int(len(s)), C.mrb_int(offset)))
}

// StrConcat appends self to other string. Returns self as a concatenated string
func (mrb *MrbState) StrConcat(s1, s2 MrbValue) { C.mrb_str_concat(mrb.p, s1.Value().v, s2.Value().v) }

// StrPlus Adds two strings together.
func (mrb *MrbState) StrPlus(s1, s2 MrbValue) Value {
	return Value{C.mrb_str_plus(mrb.p, s1.Value().v, s2.Value().v)}
}

// PtrToStr represents pointer as a string
func (mrb *MrbState) PtrToStr(p uintptr) RString {
	return RString{RValue{
		C._mrb_ptr_to_str(mrb.p, C.uintptr_t(p)),
		mrb,
	}}
	// C.mrb_ptr_to_str() API is called via underscore helper
}

// ObjAsString Returns an object as a Ruby string
func (mrb *MrbState) ObjAsString(obj MrbValue) RString {
	return RString{RValue{
		C.mrb_obj_as_string(mrb.p, obj.Value().v),
		mrb,
	}}
}

// StrResize Resizes the string. Returns the amount of characters in the specified by len
func (mrb *MrbState) StrResize(str MrbValue, len int) Value {
	return Value{C.mrb_str_resize(mrb.p, str.Value().v, C.mrb_int(len))}
}

// StrSubstr Returns a sub string.
func (mrb *MrbState) StrSubstr(str MrbValue, beg, len int) Value {
	return Value{C.mrb_str_substr(mrb.p, str.Value().v, C.mrb_int(beg), C.mrb_int(len))}
}

// EnsureStringType returns str as a String, or a TypeError for anything else
// (mrb_ensure_string_type; it does not call to_str)
func (mrb *MrbState) EnsureStringType(str MrbValue) (RString, error) {
	r, err := mrb.protectedOp(C.GO_MRB_OP_ENSURE_STRING, str)
	if err != nil {
		return RString{}, err
	}
	return RString{RValue{r.v, mrb}}, nil
}

// StringType is obsolete; use EnsureStringType
func (mrb *MrbState) StringType(str MrbValue) (RString, error) {
	return mrb.EnsureStringType(str)
}

// StrBufNew string new with buffer
// obsolete: user StrNewCapa
func (mrb *MrbState) StrBufNew(capa int) RString {
	return mrb.StrNewCapa(capa)
}

// StrNewCapa string new with buffer
func (mrb *MrbState) StrNewCapa(capa int) RString {
	return RString{RValue{
		C.mrb_str_new_capa(mrb.p, C.mrb_int(capa)),
		mrb,
	}}
}

// StringCstr string from mrb_value
func (mrb *MrbState) StringCstr(str MrbValue) string {
	v := str.Value().v
	return C.GoString(C.mrb_string_cstr(mrb.p, v))
}

// StringValueCstr string from mrb_value; `str` will be updated
func (mrb *MrbState) StringValueCstr(str MrbValue) string {
	v := str.Value().v
	return C.GoString(C.mrb_string_value_cstr(mrb.p, &v))
}

// StrDup Duplicates a string object.
func (mrb *MrbState) StrDup(str MrbValue) Value {
	return Value{C.mrb_str_dup(mrb.p, str.Value().v)}
}

// StrIntern Returns a Symbol Value from a Ruby string
func (mrb *MrbState) StrIntern(str MrbValue) Value {
	return Value{C.mrb_str_intern(mrb.p, str.Value().v)}
}

// StrToInteger str value to integer value
func (mrb *MrbState) StrToInteger(str MrbValue, base int, badcheck bool) Value {
	return Value{C.mrb_str_to_integer(mrb.p, str.Value().v, C.mrb_int(base), iifmb(badcheck))}
}

// StrToDbl str value to float64
func (mrb *MrbState) StrToDbl(str MrbValue, badcheck bool) float64 {
	return float64(C.mrb_str_to_dbl(mrb.p, str.Value().v, iifmb(badcheck)))
}

// StrToStr Returns a converted string type.
// for type checking, non converting `mrb_to_str` is recommended.
// obsolete: use `mrb_obj_as_string()` instead.
func (mrb *MrbState) StrToStr(str MrbValue) Value {
	return Value{C.mrb_obj_as_string(mrb.p, str.Value().v)}
}

// StrEqual  Returns true if the strings match and false if the strings don't match
func (mrb *MrbState) StrEqual(str1, str2 MrbValue) bool {
	return C.mrb_str_equal(mrb.p, str1.Value().v, str2.Value().v) != false
}

// StrCat Returns a concatenated string comprised of a Ruby string and a Go string.
func (mrb *MrbState) StrCat(str MrbValue, s string) Value {
	if len(s) == 0 {
		return str.Value()
	}
	v := Value{C.mrb_str_cat(mrb.p, str.Value().v, (*C.char)(unsafe.Pointer(unsafe.StringData(s))), C.size_t(len(s)))}
	runtime.KeepAlive(s)
	return v
}

// StrCatBytes Returns a concatenated string comprised of a Ruby string and []byte
func (mrb *MrbState) StrCatBytes(str MrbValue, b []byte) Value {
	if len(b) == 0 {
		return str.Value()
	}
	return Value{C.mrb_str_cat(mrb.p, str.Value().v, (*C.char)(unsafe.Pointer(&b[0])), C.size_t(len(b)))}
}

// StrCatCstr Returns a concatenated string comprised of a Ruby string and a C string.
func (mrb *MrbState) StrCatCstr(v MrbValue, s string) Value {
	return mrb.StrCat(v, s)
	// pure C.mrb_str_cat_cstr() is never called
}

// StrCatStr concat
func (mrb *MrbState) StrCatStr(str, str2 MrbValue) Value {
	return Value{C.mrb_str_cat_str(mrb.p, str.Value().v, str2.Value().v)}
}

// StrAppend Adds str2 to the end of str1
func (mrb *MrbState) StrAppend(str, str2 MrbValue) Value {
	return Value{C.mrb_str_append(mrb.p, str.Value().v, str2.Value().v)}
}

// StrCmp  Returns 0 if both Ruby strings are equal. Returns a value < 0 if Ruby
// str1 is less than Ruby str2. Returns a value > 0 if Ruby str2 is greater than Ruby str1.
func (mrb *MrbState) StrCmp(str1, str2 MrbValue) int {
	return int(C.mrb_str_cmp(mrb.p, str1.Value().v, str2.Value().v))
}

// StrToCstr Returns a newly allocated string from a Ruby string.
func (mrb *MrbState) StrToCstr(str MrbValue) string {
	if !MrbStringP(str) {
		mrb.Raise(mrb.ETypeError(), "expected String")
		return ""
	}

	return C.GoStringN(C.mrb_str_to_cstr(mrb.p, str.Value().v), C.int(RStringLen(str)))
}

// Bytes returns a bytes from ruby MrbValue interface
// MrbValue must be of string type, or function panics
func (mrb *MrbState) Bytes(str MrbValue) []byte {
	if !MrbStringP(str) {
		panic("expected String value")
	}
	cstr := C.mrb_str_to_cstr(mrb.p, str.Value().v)
	return C.GoBytes(unsafe.Pointer(cstr), C.int(RStringLen(str)))
}

// StrCat2 For backward compatibility
func (mrb *MrbState) StrCat2(str MrbValue, s string) Value {
	return mrb.StrCatCstr(str, s)
}

// StrBufAppend For backward compatibility
func (mrb *MrbState) StrBufAppend(str, str2 MrbValue) Value {
	return mrb.StrCatStr(str, str2)
}

// Intentionally left unsuported
// C.mrb_string_value_ptr() - obsolete
// C.mrb_string_value_len() - obsolete

// EncodingClass returns Ruby's Encoding: core_ext's class, or the module of
// the mruby-encoding gem in a state where core_ext is not loaded.
func (mrb *MrbState) EncodingClass() RClass {
	return mrb.ClassPtr(mrb.ObjectClass().ConstGet("Encoding"))
}

// StrDupFrozen returns str frozen: str itself when it already is, a frozen
// copy otherwise (mrb_str_dup_frozen)
func (mrb *MrbState) StrDupFrozen(str MrbValue) (Value, error) {
	return mrb.protectedOp(C.GO_MRB_OP_STR_DUP_FROZEN, str)
}

// StrByteSubseq returns len bytes of str from byte offset beg, whatever the
// encoding (mrb_str_byte_subseq); the caller keeps beg and len in range
func (mrb *MrbState) StrByteSubseq(str MrbValue, beg, length int) (Value, error) {
	v := str.Value()
	if !v.IsString() {
		return nilValue, ETypeError("expected String, got %v", mrb.TypeName(v))
	}
	if n := RStringLen(v); beg < 0 || length < 0 || beg+length > n {
		return nilValue, EIndexError("byte range %d...%d outside string of %d bytes", beg, beg+length, n)
	}
	var result C.mrb_value
	status := C._mrb_str_byte_subseq(mrb.p, v.v, C.mrb_int(beg), C.mrb_int(length), &result)
	if err := mrb.protectedOutcomeError(Value{result}, status); err != nil {
		return nilValue, err
	}
	return Value{result}, nil
}

// StrBinary reports whether s has mruby's binary encoding flag (BINARY, or
// an encoding core_ext tags it with); a String without it is UTF-8 or
// US-ASCII
func StrBinary(s Value) bool {
	return C._orb_str_binary_p(s.v) != 0
}

// String coderanges (StrCoderange)
const (
	StrASCII  = 1 // ASCII only
	StrValid  = 2 // valid UTF-8 with non-ASCII characters
	StrBroken = 3 // invalid UTF-8
	StrBytes  = 4 // mruby's binary flag: BINARY or a tagged encoding
)

// StrCoderange is what s holds (StrASCII .. StrBytes), from mruby's cached
// coderange: the string is walked once, not on every call
func (mrb *MrbState) StrCoderange(s Value) int {
	return int(C._orb_str_cr(mrb.p, s.v))
}

// StrNewUSASCII returns a new US-ASCII String of s, which must be ASCII
// only (as MRI's Integer#to_s or Time#to_s results are)
func (mrb *MrbState) StrNewUSASCII(s string) Value {
	v := mrb.StrNew(s)
	C._orb_str_set_us_ascii(v.v)
	return v
}
