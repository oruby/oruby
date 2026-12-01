//go:build oruby_pure

package rack_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/oruby/oruby/gem/base64"
	_ "github.com/oruby/oruby/gem/date"
	_ "github.com/oruby/oruby/gem/digest"
	_ "github.com/oruby/oruby/gem/io"
	_ "github.com/oruby/oruby/gem/io/file"
	_ "github.com/oruby/oruby/gem/json"
	_ "github.com/oruby/oruby/gem/nethttp"
	_ "github.com/oruby/oruby/gem/regexp"
	_ "github.com/oruby/oruby/gem/regexp/full"
	_ "github.com/oruby/oruby/gem/strscan"
	_ "github.com/oruby/oruby/gem/time"
	_ "github.com/oruby/oruby/gem/uri"
	"github.com/oruby/oruby/pure"
)

func TestActiveSupportPure(t *testing.T) {
	orubyc := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	home, _ := os.UserHomeDir()
	gemsDir := filepath.Join(home, ".local/share/mise/installs/ruby/4.0.10/lib/ruby/gems/4.0.0/gems")
	asLib := filepath.Join(gemsDir, "activesupport-8.1.4.1/lib")
	i18nLib := filepath.Join(gemsDir, "i18n-1.15.2/lib")
	if _, err := os.Stat(asLib); err != nil {
		t.Skipf("activesupport-8.1.4.1 not installed at %s: %v", asLib, err)
	}

	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()

	mrb := pure.Open()
	defer mrb.Close()
	mrb.SetEvalCompiler(sub)

	loaded := map[string]bool{}
	loadPaths := []string{asLib, i18nLib}
	var currentFile string

	var loadFile func(req string, relDir string) (bool, error)
	loadFile = func(req string, relDir string) (bool, error) {
		if loaded[req] {
			return false, nil
		}
		candidates := []string{}
		if relDir != "" {
			candidates = append(candidates, filepath.Join(relDir, req))
			if !strings.HasSuffix(req, ".rb") {
				candidates = append(candidates, filepath.Join(relDir, req+".rb"))
			}
		} else {
			for _, lp := range loadPaths {
				candidates = append(candidates, filepath.Join(lp, req))
				if !strings.HasSuffix(req, ".rb") {
					candidates = append(candidates, filepath.Join(lp, req+".rb"))
				}
			}
		}
		for _, p := range candidates {
			st, err := os.Stat(p)
			if err == nil && !st.IsDir() {
				abs, _ := filepath.Abs(p)
				if loaded[abs] {
					return false, nil
				}
				loaded[abs] = true
				loaded[req] = true
				src, err := os.ReadFile(abs)
				if err != nil {
					return false, err
				}
				prevFile := currentFile
				currentFile = abs
				_, err = mrb.EvalString(string(src), abs, 1, mrb.TopSelf(), mrb.ObjectClass())
				currentFile = prevFile
				if err != nil {
					return false, err
				}
				return true, nil
			}
		}
		ok, err := mrb.Require(req)
		if err == nil {
			loaded[req] = true
		}
		return ok, err
	}

	k := mrb.KernelModule()
	mrb.DefineModuleFunctionV(k, "require", func(mrb *pure.MrbState, _ pure.Value) pure.Value {
		a := mrb.GetArgs()
		req := a.Item(0).String()
		ok, err := loadFile(req, "")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return pure.BoolValue(ok)
	}, pure.ArgsReq(1))
	mrb.DefineModuleFunctionV(k, "require_relative", func(mrb *pure.MrbState, _ pure.Value) pure.Value {
		a := mrb.GetArgs()
		req := a.Item(0).String()
		dir := ""
		if currentFile != "" {
			dir = filepath.Dir(currentFile)
		}
		ok, err := loadFile(req, dir)
		if err != nil {
			return mrb.RaiseError(err)
		}
		return pure.BoolValue(ok)
	}, pure.ArgsReq(1))

	_, err := mrb.EvalString(`
		require "thread"
		require "monitor"
		require "concurrent-ruby"
		require "active_support/version"
		require "active_support/core_ext/object/blank"
		require "active_support/concern"
		require "active_support/inflector"
		require "active_support/core_ext/hash/indifferent_access"

		raise "blank" unless "".blank? && !"x".blank? && "x".present?
		raise "inflector" unless "active_record".camelize == "ActiveRecord" && "ActiveRecord".underscore == "active_record"
		h = ActiveSupport::HashWithIndifferentAccess.new(a: 1)
		raise "hwia" unless h["a"] == 1 && h[:a] == 1
	`, "as_test.rb", 1, mrb.TopSelf(), nil)
	if err != nil {
		if re, ok := err.(*pure.RubyError); ok {
			bt, _ := mrb.Funcall(re.Exception(), "backtrace")
			t.Fatalf("ActiveSupport pure boot failed: %v\nbacktrace: %v", err, pure.RArraySlice(bt))
		}
		t.Fatalf("ActiveSupport pure boot failed: %v", err)
	}
}
