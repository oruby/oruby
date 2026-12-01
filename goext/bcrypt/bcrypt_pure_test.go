//go:build oruby_pure

package bcrypt_test

import (
	"testing"

	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/goext/bcrypt"
	"github.com/oruby/oruby/pure"
)

func TestBcryptPure(t *testing.T) {
	mrb := pure.Open()
	if _, err := mrb.Require("bcrypt"); err != nil {
		t.Fatalf("require bcrypt: %v", err)
	}
	bcryptMod := mrb.ModuleGet("BCrypt")
	pwCls, _ := mrb.ConstGet(bcryptMod, mrb.Intern("Password"))
	hashVal, err := mrb.Funcall(pwCls, "create", mrb.StrNew("my-secret-password"))
	if err != nil {
		t.Fatalf("BCrypt::Password.create: %v", err)
	}
	pw, err := mrb.Funcall(pwCls, "new", hashVal)
	if err != nil {
		t.Fatalf("BCrypt::Password.new: %v", err)
	}
	okV, err := mrb.Funcall(pw, "==", mrb.StrNew("my-secret-password"))
	if err != nil || !okV.Bool() {
		t.Fatalf("BCrypt::Password#== true expected, got %v err=%v", okV.Bool(), err)
	}
	badV, err := mrb.Funcall(pw, "==", mrb.StrNew("wrong"))
	if err != nil || badV.Bool() {
		t.Fatalf("BCrypt::Password#== false expected, got %v err=%v", badV.Bool(), err)
	}
}
