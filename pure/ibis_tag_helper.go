package pure

import (
	"bytes"
	"strconv"
	"strings"
)

var tagBooleanAttrs = map[string]struct{}{
	"allowfullscreen":     {},
	"allowpaymentrequest": {},
	"async":               {},
	"autofocus":           {},
	"autoplay":            {},
	"checked":             {},
	"compact":             {},
	"controls":            {},
	"declare":             {},
	"default":             {},
	"defaultchecked":      {},
	"defaultmuted":        {},
	"defaultselected":     {},
	"defer":               {},
	"disabled":            {},
	"enabled":             {},
	"formnovalidate":      {},
	"hidden":              {},
	"indeterminate":       {},
	"inert":               {},
	"ismap":               {},
	"itemscope":           {},
	"loop":                {},
	"multiple":            {},
	"muted":               {},
	"nohref":              {},
	"nomodule":            {},
	"noresize":            {},
	"noshade":             {},
	"novalidate":          {},
	"nowrap":              {},
	"open":                {},
	"pauseonexit":         {},
	"playsinline":         {},
	"readonly":            {},
	"required":            {},
	"reversed":            {},
	"scoped":              {},
	"seamless":            {},
	"selected":            {},
	"sortable":            {},
	"truespeed":           {},
	"typemustmatch":       {},
	"visible":             {},
}

func isValidXMLAttrName(b []byte) bool {
	if len(b) == 0 {
		return true
	}
	for _, c := range b {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' || c == ':' || c == '.' {
			continue
		}
		return false
	}
	return true
}

func tagNameBytes(mrb *MrbState, v Value) ([]byte, bool) {
	switch v.Type() {
	case MrbTTSymbol:
		return []byte(mrb.Name(v.Sym())), true
	case MrbTTString:
		if v.basic().classID == classIDOf(mrb.stringClass) && !strOdd(v.str()) {
			return v.str().bytes(), true
		}
	}
	return nil, false
}

func isBlankTagKey(b []byte) (bool, bool) {
	return isBlankBytesCheck(b)
}

func appendAttrValQuoted(dst *[]byte, src []byte) {
	if !bytes.ContainsRune(src, '"') {
		*dst = append(*dst, src...)
		return
	}
	for _, b := range src {
		if b == '"' {
			*dst = append(*dst, "&quot;"...)
		} else {
			*dst = append(*dst, b)
		}
	}
}

func appendTagAttrValue(mrb *MrbState, dst *[]byte, v Value, escape bool, safeBufCls *RClass) bool {
	switch v.Type() {
	case MrbTTSymbol:
		src := []byte(mrb.Name(v.Sym()))
		if escape {
			appendHTMLEscaped(dst, src)
		} else {
			appendAttrValQuoted(dst, src)
		}
		return true
	case MrbTTString:
		cls := mrb.basicClass(v.basic())
		src := v.str().bytes()
		if strOdd(v.str()) {
			return false
		}
		if safeBufCls != nil && cls == safeBufCls {
			if escape && !mrb.erbFast.safeBufIsSafe(mrb, v) {
				return false // changed since html_safe: Ruby escapes it
			}
			appendAttrValQuoted(dst, src)
			return true
		}
		if cls != mrb.stringClass {
			return false
		}
		if escape {
			appendHTMLEscaped(dst, src)
		} else {
			appendAttrValQuoted(dst, src)
		}
		return true
	case MrbTTInteger:
		if v&1 == 0 {
			return false
		}
		*dst = strconv.AppendInt(*dst, v.Int(), 10)
		return true
	case MrbTTTrue:
		*dst = append(*dst, "true"...)
		return true
	case MrbTTFalse:
		*dst = append(*dst, "false"...)
		return true
	default:
		return false
	}
}

func appendSingleTagOption(mrb *MrbState, dst *[]byte, keyBytes []byte, val Value, escape bool, safeBufCls *RClass) bool {
	if escape && !isValidXMLAttrName(keyBytes) {
		return false
	}
	startLen := len(*dst)
	*dst = append(*dst, keyBytes...)
	*dst = append(*dst, '=', '"')
	if !appendTagAttrValue(mrb, dst, val, escape, safeBufCls) {
		*dst = (*dst)[:startLen]
		return false
	}
	*dst = append(*dst, '"')
	return true
}

func appendTagOptions(mrb *MrbState, dst *[]byte, options Value, escape bool, safeBufCls *RClass) bool {
	if options.IsNil() {
		return true
	}
	if options.Type() != MrbTTHash || options.hash().classID != classIDOf(mrb.hashClass) {
		return false
	}
	h := options.hash()
	if h.nlive == 0 {
		return true
	}
	startLen := len(*dst)
	okAll := true
	h.each(func(key, val Value) bool {
		kBytes, ok := tagNameBytes(mrb, key)
		if !ok {
			okAll = false
			return false
		}
		blank, okBlank := isBlankTagKey(kBytes)
		if !okBlank {
			okAll = false
			return false
		}
		if blank {
			return true
		}
		kStr := string(kBytes)
		if (kStr == "data" || kStr == "aria") && val.Type() == MrbTTHash && val.hash().classID == classIDOf(mrb.hashClass) {
			sub := val.hash()
			sub.each(func(sk, sv Value) bool {
				skBytes, ok := tagNameBytes(mrb, sk)
				if !ok {
					okAll = false
					return false
				}
				sBlank, okSBlank := isBlankTagKey(skBytes)
				if !okSBlank {
					okAll = false
					return false
				}
				if sBlank || sv.IsNil() {
					return true
				}
				dashed := strings.ReplaceAll(string(skBytes), "_", "-")
				attrName := kStr + "-" + dashed
				*dst = append(*dst, ' ')
				if !appendSingleTagOption(mrb, dst, []byte(attrName), sv, escape, safeBufCls) {
					okAll = false
					return false
				}
				return true
			})
			return okAll
		}
		if _, isBool := tagBooleanAttrs[kStr]; isBool {
			if val.Truthy() {
				*dst = append(*dst, ' ')
				*dst = append(*dst, kBytes...)
				*dst = append(*dst, '=', '"')
				*dst = append(*dst, kBytes...)
				*dst = append(*dst, '"')
			}
			return true
		}
		if val.IsNil() {
			return true
		}
		*dst = append(*dst, ' ')
		if !appendSingleTagOption(mrb, dst, kBytes, val, escape, safeBufCls) {
			okAll = false
			return false
		}
		return true
	})
	if !okAll {
		*dst = (*dst)[:startLen]
		return false
	}
	return true
}

// wrapIbisMethod wraps name on target with a guarded Go fast path, delegating
// unhandled cases back to the original Ruby method.
func (mrb *MrbState) wrapIbisMethod(target *RClass, name string, fn func(m *MrbState, self Value, args []Value, kw, blk Value, fallback func() Value) Value) {
	if target == nil {
		return
	}
	mid := mrb.Intern(name)
	orig, owner := mrb.FindMethod(target, mid)
	if !orig.Defined() {
		return
	}
	mrb.DefineMethodV(target, name, func(m *MrbState, self Value) Value {
		args := m.GetArgs()
		kw := m.GetArgsKw()
		if !kw.IsNil() && len(args) > 0 && args[len(args)-1] == kw {
			args = args[:len(args)-1]
		}
		blk := m.GetArgsBlock()
		var blkProc *RProc
		if blk.Type() == MrbTTProc {
			blkProc = blk.proc()
		}
		fallback := func() Value {
			v, err := m.callFoundMethodKw(self, mid, orig, owner, args, kw, blkProc)
			if err != nil {
				m.exc = m.errExc(err)
				return nilValue
			}
			return v
		}
		return fn(m, self, args, kw, blk, fallback)
	}, ArgsAny())
}

// IbisInstallFastTagBuilder wraps ActionView::Helpers::TagHelper::TagBuilder's
// hot tag-formatting methods (plus TagHelper.ensure_valid_html5_tag_name,
// ActiveSupport::SafeBuffer#html_safe?, and ActionController::RequestForgeryProtection#xor_byte_strings)
// with guarded Go fast paths, delegating exotic types back to the original Ruby methods.
func (mrb *MrbState) IbisInstallFastTagBuilder() error {
	if sbCls, _ := resolveSnapshotOwner(mrb, "ActiveSupport::SafeBuffer"); sbCls != nil {
		mrb.wrapIbisMethod(sbCls, "html_safe?", func(m *MrbState, self Value, args []Value, kw, blk Value, fallback func() Value) Value {
			if len(args) != 0 || !kw.IsNil() || !blk.IsNil() {
				return fallback()
			}
			return TrueValue()
		})
	}

	if thCls, _ := resolveSnapshotOwner(mrb, "ActionView::Helpers::TagHelper"); thCls != nil {
		if sc, err := mrb.SingletonClass(thCls.Value()); err == nil && sc != nil {
			mrb.wrapIbisMethod(sc, "ensure_valid_html5_tag_name", func(m *MrbState, self Value, args []Value, kw, blk Value, fallback func() Value) Value {
				if len(args) != 1 || !kw.IsNil() || !blk.IsNil() {
					return fallback()
				}
				nameBytes, ok := tagNameBytes(m, args[0])
				if !ok || len(nameBytes) == 0 {
					return fallback()
				}
				c0 := nameBytes[0]
				if !((c0 >= 'a' && c0 <= 'z') || (c0 >= 'A' && c0 <= 'Z')) {
					return fallback()
				}
				for _, c := range nameBytes[1:] {
					if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-') {
						return fallback()
					}
				}
				return nilValue
			})
		}
	}

	if rfpCls, _ := resolveSnapshotOwner(mrb, "ActionController::RequestForgeryProtection"); rfpCls != nil {
		mrb.wrapIbisMethod(rfpCls, "xor_byte_strings", func(m *MrbState, self Value, args []Value, kw, blk Value, fallback func() Value) Value {
			if len(args) != 2 || !kw.IsNil() || !blk.IsNil() {
				return fallback()
			}
			s1, s2 := args[0], args[1]
			if s1.Type() != MrbTTString || s2.Type() != MrbTTString ||
				s1.basic().classID != classIDOf(m.stringClass) || s2.basic().classID != classIDOf(m.stringClass) {
				return fallback()
			}
			b1, b2 := s1.str().bytes(), s2.str().bytes()
			if len(b1) > len(b2) {
				return fallback()
			}
			out := make([]byte, len(b2))
			copy(out, b2)
			for i, v := range b1 {
				out[i] ^= v
			}
			res := m.StrNewOwned(out)
			res.str().flags |= s2.str().flags & strFlagBinary
			return res
		})
	}

	if asCls, _ := resolveSnapshotOwner(mrb, "ActiveModel::AttributeSet"); asCls != nil {
		symAttrs := mrb.Intern("@attributes")
		mrb.wrapIbisMethod(asCls, "[]", func(m *MrbState, self Value, args []Value, kw, blk Value, fallback func() Value) Value {
			if len(args) != 1 || !kw.IsNil() || !blk.IsNil() {
				return fallback()
			}
			b := self.basic()
			t := mrb.basicIV(b)
			if t.shape == nil {
				return fallback()
			}
			attrsVal, ok := t.get(symAttrs)
			if !ok || attrsVal.Type() != MrbTTHash || attrsVal.hash().classID != classIDOf(m.hashClass) {
				return fallback()
			}
			if v, ok := attrsVal.hash().get(m, args[0]); ok && v.Truthy() {
				return v
			}
			return fallback()
		})
	}

	cls, _ := resolveSnapshotOwner(mrb, "ActionView::Helpers::TagHelper::TagBuilder")
	if cls == nil {
		return nil
	}

	wrap := func(name string, fn func(m *MrbState, self Value, args []Value, kw, blk Value, fallback func() Value) Value) {
		mrb.wrapIbisMethod(cls, name, fn)
	}

	wrap("tag_options", func(m *MrbState, self Value, args []Value, kw, blk Value, fallback func() Value) Value {
		if !kw.IsNil() || !blk.IsNil() || (len(args) != 1 && len(args) != 2) {
			return fallback()
		}
		escape := true
		if len(args) == 2 {
			escape = args[1].Truthy()
		}
		ef := &m.erbFast
		ef.refresh(m)
		var buf []byte
		if !appendTagOptions(m, &buf, args[0], escape, ef.safeBufCls) {
			return fallback()
		}
		if len(buf) == 0 {
			return nilValue
		}
		return m.StrNewOwned(buf)
	})

	wrap("tag_option", func(m *MrbState, self Value, args []Value, kw, blk Value, fallback func() Value) Value {
		if !kw.IsNil() || !blk.IsNil() || len(args) != 3 {
			return fallback()
		}
		keyBytes, ok := tagNameBytes(m, args[0])
		if !ok {
			return fallback()
		}
		ef := &m.erbFast
		ef.refresh(m)
		var buf []byte
		if !appendSingleTagOption(m, &buf, keyBytes, args[1], args[2].Truthy(), ef.safeBufCls) {
			return fallback()
		}
		return m.StrNewOwned(buf)
	})

	wrap("content_tag_string", func(m *MrbState, self Value, args []Value, kw, blk Value, fallback func() Value) Value {
		if !kw.IsNil() || !blk.IsNil() || (len(args) != 3 && len(args) != 4) {
			return fallback()
		}
		ef := &m.erbFast
		ef.refresh(m)
		if ef.safeBufCls == nil {
			return fallback()
		}
		nameBytes, ok := tagNameBytes(m, args[0])
		if !ok {
			return fallback()
		}
		escape := true
		if len(args) == 4 {
			escape = args[3].Truthy()
		}
		var buf []byte
		buf = make([]byte, 0, 64)
		buf = append(buf, '<')
		buf = append(buf, nameBytes...)
		if !args[2].IsNil() {
			if !appendTagOptions(m, &buf, args[2], escape, ef.safeBufCls) {
				return fallback()
			}
		}
		buf = append(buf, '>')
		if len(nameBytes) == 8 && string(nameBytes) == "textarea" {
			buf = append(buf, '\n')
		}
		content := args[1]
		if !content.IsNil() {
			switch content.Type() {
			case MrbTTString:
				ccls := m.basicClass(content.basic())
				src := content.str().bytes()
				if strOdd(content.str()) {
					return fallback()
				}
				if ccls == ef.safeBufCls {
					buf = append(buf, src...)
				} else if ccls == m.stringClass {
					if escape && len(src) > 0 {
						appendHTMLEscaped(&buf, src)
					} else {
						buf = append(buf, src...)
					}
				} else {
					return fallback()
				}
			case MrbTTSymbol:
				src := []byte(m.Name(content.Sym()))
				if escape {
					appendHTMLEscaped(&buf, src)
				} else {
					buf = append(buf, src...)
				}
			case MrbTTInteger:
				if content&1 == 0 {
					return fallback()
				}
				buf = strconv.AppendInt(buf, content.Int(), 10)
			default:
				return fallback()
			}
		}
		buf = append(buf, '<', '/')
		buf = append(buf, nameBytes...)
		buf = append(buf, '>')
		res := m.StrNewOwned(buf)
		res.basic().setClass(ef.safeBufCls)
		return res
	})

	wrap("self_closing_tag_string", func(m *MrbState, self Value, args []Value, kw, blk Value, fallback func() Value) Value {
		if !kw.IsNil() || !blk.IsNil() || len(args) < 2 || len(args) > 4 {
			return fallback()
		}
		ef := &m.erbFast
		ef.refresh(m)
		if ef.safeBufCls == nil {
			return fallback()
		}
		nameBytes, ok := tagNameBytes(m, args[0])
		if !ok {
			return fallback()
		}
		escape := true
		if len(args) >= 3 {
			escape = args[2].Truthy()
		}
		suffix := []byte(" />")
		if len(args) == 4 {
			s, ok := tagNameBytes(m, args[3])
			if !ok {
				return fallback()
			}
			suffix = s
		}
		var buf []byte
		buf = make([]byte, 0, 64)
		buf = append(buf, '<')
		buf = append(buf, nameBytes...)
		if !args[1].IsNil() {
			if !appendTagOptions(m, &buf, args[1], escape, ef.safeBufCls) {
				return fallback()
			}
		}
		buf = append(buf, suffix...)
		res := m.StrNewOwned(buf)
		res.basic().setClass(ef.safeBufCls)
		return res
	})

	return nil
}
