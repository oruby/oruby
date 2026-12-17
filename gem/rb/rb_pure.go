//go:build oruby_pure

// Package rb contains helpers shared by the Go implemented standard library
// gems (digest, uri, date, ...).
package rb

import (
	"crypto/sha256"
	_ "embed"
	"fmt"
	"strings"
	"sync"

	"github.com/oruby/oruby/pure"
)

//go:embed precompiled.orb
var precompiledOrbBytes []byte

var (
	precompiledOrbOnce sync.Once
	precompiledOrbVal  *pure.OrbFile
)

func getPrecompiledOrb() *pure.OrbFile {
	precompiledOrbOnce.Do(func() {
		if len(precompiledOrbBytes) == 0 {
			return
		}
		orb, err := pure.ParseOrb("<internal:rb_precompiled.orb>", precompiledOrbBytes)
		if err != nil {
			return
		}
		precompiledOrbVal = orb
	})
	return precompiledOrbVal
}

// LoadRuby evaluates embedded Ruby glue code of a gem. Errors are fatal:
// the source is part of the binary.
func LoadRuby(mrb *pure.MrbState, name string, src []byte) {
	if err := LoadRubyE(mrb, name, src); err != nil {
		panic(fmt.Sprintf("%s: %v", name, err))
	}
}

// LoadRubyE evaluates embedded Ruby glue code of a gem and returns any error.
func LoadRubyE(mrb *pure.MrbState, name string, src []byte) error {
	if orb := getPrecompiledOrb(); orb != nil {
		sum := fmt.Sprintf("%x", sha256.Sum256(src))
		if e, ok := orb.Lookup(sum); ok {
			_, err := mrb.LoadIrepBytes(orb.EntryData(e))
			return err
		}
	}
	if mrb.EvalCompiler() != nil {
		_, err := mrb.EvalString(string(src), name, 1, mrb.TopSelf(), mrb.ObjectClass())
		return err
	}
	return fmt.Errorf("pure: %s not found in precompiled.orb", name)
}

// LoadPrecompiled evaluates a named bytecode entry in the shared ORB.
func LoadPrecompiled(mrb *pure.MrbState, name string) error {
	if orb := getPrecompiledOrb(); orb != nil {
		if entry, ok := orb.Lookup(name); ok {
			_, err := mrb.LoadIrepBytes(orb.EntryData(entry))
			return err
		}
	}
	return fmt.Errorf("pure: %s not found in precompiled.orb", name)
}

// DataClass makes instances of c carry Go data (see Get/Set).
func DataClass(c *pure.RClass) *pure.RClass {
	pure.MrbSetInstanceTT(c, pure.MrbTTCData)
	return c
}

// Set attaches Go value to object created from DataClass.
func Set(mrb *pure.MrbState, self pure.Value, v interface{}) {
	mrb.DataSetInterface(self, v)
}

// Get returns Go value attached to object.
func Get[T any](mrb *pure.MrbState, self pure.Value) (T, bool) {
	var zero T
	if self.Type() != pure.MrbTTCData {
		return zero, false
	}
	v, ok := mrb.DataGetInterface(self).(T)
	return v, ok
}

// TypeName returns class name for error messages.
func TypeName(mrb *pure.MrbState, v pure.Value) string {
	switch {
	case v.IsNil():
		return "nil"
	case v.IsTrue():
		return "true"
	case v.IsFalse():
		return "false"
	}
	return mrb.ClassOf(v).Name()
}

// Bytes converts String (or object responding to to_str) to bytes.
func Bytes(mrb *pure.MrbState, v pure.Value) ([]byte, error) {
	if v.Type() == pure.MrbTTString {
		return v.Bytes(), nil
	}
	if !v.IsNil() && mrb.RespondTo(v, mrb.Intern("to_str")) {
		s, err := mrb.Funcall(v, "to_str")
		if err != nil {
			return nil, err
		}
		if s.Type() == pure.MrbTTString {
			return s.Bytes(), nil
		}
	}
	return nil, fmt.Errorf("no implicit conversion of %s into String", TypeName(mrb, v))
}

// Str converts String (or object responding to to_str) to Go string.
func Str(mrb *pure.MrbState, v pure.Value) (string, error) {
	b, err := Bytes(mrb, v)
	return string(b), err
}

// Int converts Integer (or object responding to to_int) to int64.
func Int(mrb *pure.MrbState, v pure.Value) (int64, error) {
	switch v.Type() {
	case pure.MrbTTInteger:
		return v.Int64(), nil
	case pure.MrbTTFloat:
		return int64(v.Float64()), nil
	}
	if !v.IsNil() && mrb.RespondTo(v, mrb.Intern("to_int")) {
		i, err := mrb.Funcall(v, "to_int")
		if err != nil {
			return 0, err
		}
		if i.Type() == pure.MrbTTInteger {
			return i.Int64(), nil
		}
	}
	return 0, fmt.Errorf("no implicit conversion of %s into Integer", TypeName(mrb, v))
}

// TypeError raises TypeError with err message.
func TypeError(mrb *pure.MrbState, err error) pure.MrbValue {
	if mrb.HasExc() {
		return mrb.Exc()
	}
	return mrb.Raise(mrb.ETypeError(), err.Error())
}

// Raise raises exception of class name.
func Raise(mrb *pure.MrbState, class string, format string, args ...interface{}) pure.MrbValue {
	cls := ClassPath(mrb, class)
	if cls.IsNil() {
		cls = mrb.ERuntimeError()
	}
	return mrb.Raise(cls, fmt.Sprintf(format, args...))
}

// ClassPath resolves constant path like "URI::Generic" (nil if missing).
func ClassPath(mrb *pure.MrbState, path string) *pure.RClass {
	cur := mrb.ObjectClass()
	for _, part := range strings.Split(path, "::") {
		if part == "" {
			continue
		}
		v, err := mrb.Funcall(cur.Value(), "const_get", mrb.StrNew(part))
		if err != nil {
			return nil
		}
		cls := v.Class()
		if cls.IsNil() {
			return nil
		}
		cur = cls
	}
	return cur
}
