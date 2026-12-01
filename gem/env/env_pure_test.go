//go:build oruby_pure

package env

import (
	"os"
	"testing"

	"github.com/oruby/oruby/pure"
)

func TestEnvPure(t *testing.T) {
	mrb := pure.Open()
	defer mrb.Close()

	if _, err := mrb.Require("env"); err != nil {
		t.Fatalf("require env: %v", err)
	}

	envObj, err := mrb.ConstGet(mrb.ObjectClass(), mrb.Intern("ENV"))
	if err != nil || envObj.IsNil() {
		t.Fatalf("ENV constant lookup failed: %v, %v", envObj, err)
	}

	t.Setenv("ORUBY_PURE_ENV_KEY", "hello_env")

	v, err := mrb.Funcall(envObj, "[]", mrb.StrNew("ORUBY_PURE_ENV_KEY"))
	if err != nil {
		t.Fatalf("ENV[]: %v", err)
	}
	if v.String() != "hello_env" {
		t.Fatalf("ENV[] = %q, want %q", v.String(), "hello_env")
	}

	if _, err := mrb.Funcall(envObj, "[]=", mrb.StrNew("ORUBY_PURE_ENV_KEY"), mrb.StrNew("updated_env")); err != nil {
		t.Fatalf("ENV[]=: %v", err)
	}
	if got := os.Getenv("ORUBY_PURE_ENV_KEY"); got != "updated_env" {
		t.Fatalf("os.Getenv = %q, want %q", got, "updated_env")
	}

	hk, err := mrb.Funcall(envObj, "has_key?", mrb.StrNew("ORUBY_PURE_ENV_KEY"))
	if err != nil || !hk.Bool() {
		t.Fatalf("ENV.has_key? = %v, %v; want true", hk, err)
	}

	hv, err := mrb.Funcall(envObj, "has_value?", mrb.StrNew("updated_env"))
	if err != nil || !hv.Bool() {
		t.Fatalf("ENV.has_value? = %v, %v; want true", hv, err)
	}

	del, err := mrb.Funcall(envObj, "delete", mrb.StrNew("ORUBY_PURE_ENV_KEY"))
	if err != nil || del.String() != "updated_env" {
		t.Fatalf("ENV.delete = %v, %v; want updated_env", del, err)
	}
	if _, ok := os.LookupEnv("ORUBY_PURE_ENV_KEY"); ok {
		t.Fatal("expected ORUBY_PURE_ENV_KEY to be unset after delete")
	}

	tos, err := mrb.Funcall(envObj, "to_s")
	if err != nil || tos.String() != "ENV" {
		t.Fatalf("ENV.to_s = %v, %v; want ENV", tos, err)
	}
}
