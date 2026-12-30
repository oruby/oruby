package env

import (
	_ "embed"
	"errors"
	"strings"
	"syscall"

	"github.com/oruby/oruby/gem/rb"
	"github.com/oruby/oruby/rt"
)

//go:embed env.rb
var envRb []byte

func init() {
	rt.Gem("env", func(mrb *rt.MrbState) interface{} {
		//env := mrb.HashNew().RValue
		//env := mrb.ClassNew(mrb.HashClass())
		env, _ := mrb.ObjectClass().New()
		mrb.DefineSingletonMethod(env, "__raw_values", envValues, mrb.ArgsNone())
		mrb.DefineSingletonMethod(env, "__raw_keys", envKeys, mrb.ArgsNone())
		mrb.DefineSingletonMethod(env, "__raw_pairs", envPairs, mrb.ArgsNone())
		mrb.DefineSingletonMethod(env, "__raw_get", envGetKey, mrb.ArgsReq(1))
		mrb.DefineSingletonMethod(env, "__raw_set", envSetKey, mrb.ArgsReq(2))
		mrb.DefineSingletonMethod(env, "__raw_delete", envDelete, mrb.ArgsReq(1))
		mrb.DefineSingletonMethod(env, "empty?", envIsEmpty, mrb.ArgsNone())
		mrb.DefineSingletonMethod(env, "length", envSize, mrb.ArgsNone())
		mrb.DefineSingletonMethod(env, "size", envSize, mrb.ArgsNone())
		mrb.DefineSingletonMethod(env, "clear", envClear, mrb.ArgsNone())
		mrb.DefineSingletonMethod(env, "to_s", envToS, mrb.ArgsNone())

		mrb.ConstSet(mrb.ObjectClass(), mrb.Intern("ENV"), env) // Object::ENV, as MRI
		//mrb.DefineGlobalConst("ENV", env)
		rb.LoadRuby(mrb, "env.rb", envRb)
		return nil
	})
}

func envValues(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	env := sysEnviron()
	ret := mrb.AryNewCapa(len(env))
	for _, s := range env {
		kv := strings.SplitN(s, "=", 2)
		mrb.AryPush(ret, mrb.StrNew(kv[1]))
	}
	return ret
}

func envKeys(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	env := sysEnviron()
	ret := mrb.AryNewCapa(len(env))
	for _, s := range env {
		kv := strings.SplitN(s, "=", 2)
		mrb.AryPush(ret, mrb.StrNew(kv[0]))
	}
	return ret
}

func envPairs(mrb *rt.MrbState, _ rt.Value) rt.MrbValue {
	env := sysEnviron()
	ret := mrb.AryNewCapa(len(env))
	arena := mrb.GCArenaSave()
	for _, entry := range env {
		key, value, ok := strings.Cut(entry, "=")
		if ok {
			mrb.AryPush(ret, mrb.AryNewFromValues(mrb.StrNew(key), mrb.StrNew(value)))
			mrb.GCArenaRestore(arena)
		}
	}
	return ret
}

func envIsEmpty(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return rt.Bool(len(sysEnviron()) == 0)
}

func envSize(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return rt.Int(len(sysEnviron()))
}

func envToS(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	return mrb.StrNew("ENV")
}

func envClear(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	sysClearenv()
	return self
}

// envString is a name or value as MRI's get_env_ptr takes it: ASCII
// compatible, without a null byte
func envString(mrb *rt.MrbState, v rt.Value, what string) (string, error) {
	if rt.StrEncoded(v) {
		enc := mrb.Call(v, "encoding")
		if c := mrb.Call(enc, "ascii_compatible?"); !c.IsNil() && !c.Bool() {
			return "", rt.EArgumentError("bad environment variable %s: ASCII incompatible encoding: %s", what, mrb.String(mrb.Call(enc, "to_s")))
		}
	}
	s := mrb.String(v)
	if strings.IndexByte(s, 0) >= 0 {
		return "", rt.EArgumentError("bad environment variable %s: contains null byte", what)
	}
	return s, nil
}

func envSetKey(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	k, v := mrb.GetArgs2()

	name, err := envString(mrb, k, "name")
	if err != nil {
		return mrb.RaiseError(err)
	}
	if v.IsNil() {
		_ = sysUnsetenv(name)
		return v
	}
	value, err := envString(mrb, v, "value")
	if err != nil {
		return mrb.RaiseError(err)
	}
	err = sysSetenv(name, value)
	if errors.Is(err, syscall.EINVAL) {
		exc := mrb.Call(mrb.ModuleGet("Errno"), "const_get", mrb.Intern("EINVAL"))
		_, err = rt.Funcall(mrb, self, "raise", exc, mrb.StrNew("setenv("+name+")"))
	}
	if err != nil {
		return mrb.RaiseError(err)
	}
	return v
}

func envGetKey(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	k, err := envString(mrb, mrb.GetArgsFirst(), "name")
	if err != nil {
		return mrb.RaiseError(err)
	}
	v, exists := sysLookupEnv(k)
	if !exists {
		return mrb.NilValue()
	}
	return mrb.StrNew(v)
}

func envDelete(mrb *rt.MrbState, self rt.Value) rt.MrbValue {
	key, err := envString(mrb, mrb.GetArgsFirst(), "name")
	if err != nil {
		return mrb.RaiseError(err)
	}
	v, exists := sysLookupEnv(key)
	if !exists {
		return mrb.NilValue()
	}
	err = sysUnsetenv(key)
	if err != nil {
		return mrb.RaiseError(err)
	}
	return mrb.StrNew(v)
}
