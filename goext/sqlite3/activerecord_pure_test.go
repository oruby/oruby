//go:build oruby_pure

package sqlite3_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/oruby/oruby/gem/stdlib"
	"github.com/oruby/oruby/pure"
)

func setupARPureLoader(mrb *pure.MrbState, loadPaths []string) {
	lpVals := make([]pure.Value, len(loadPaths))
	for i, p := range loadPaths {
		lpVals[i] = mrb.StringValue(p)
	}
	lpAry := mrb.AryNewFromValues(lpVals...)
	mrb.SetGV("$LOAD_PATH", lpAry)
	mrb.SetGV("$:", lpAry)

	loaded := map[string]bool{}
	var currentFile string

	var loadFile func(req string, relDir string) (bool, error)
	loadFile = func(req string, relDir string) (bool, error) {
		if relDir == "" && loaded[req] {
			return false, nil
		}
		if req == "nokogiri" && mrb.ClassDefined("Nokogiri") {
			loaded[req] = true
			return false, nil
		}
		var candidates []string
		if relDir != "" {
			candidates = append(candidates, filepath.Join(relDir, req))
			if !strings.HasSuffix(req, ".rb") {
				candidates = append(candidates, filepath.Join(relDir, req+".rb"))
			}
		} else if filepath.IsAbs(req) {
			candidates = append(candidates, req)
			if !strings.HasSuffix(req, ".rb") {
				candidates = append(candidates, req+".rb")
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
				if relDir == "" {
					loaded[req] = true
				}
				src, err := os.ReadFile(abs)
				if err != nil {
					return false, err
				}
				if lf := mrb.GetGV("$LOADED_FEATURES"); lf.Type() == pure.MrbTTArray {
					mrb.AryPush(lf, mrb.StrNew(abs))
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
			if ok {
				if lf := mrb.GetGV("$LOADED_FEATURES"); lf.Type() == pure.MrbTTArray {
					mrb.AryPush(lf, mrb.StrNew(req))
				}
			}
		}
		return ok, err
	}

	k := mrb.KernelModule()
	mrb.DefineModuleFunctionV(k, "require", func(mrb *pure.MrbState, _ pure.Value) pure.Value {
		req := mrb.GetArgsFirst().String()
		ok, err := loadFile(req, "")
		if err != nil {
			return mrb.RaiseError(err)
		}
		return pure.BoolValue(ok)
	}, pure.ArgsReq(1))
	mrb.DefineModuleFunctionV(k, "require_relative", func(mrb *pure.MrbState, _ pure.Value) pure.Value {
		req := mrb.GetArgsFirst().String()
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
}

func TestActiveRecordPure(t *testing.T) {
	orubyc := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	home, _ := os.UserHomeDir()
	gemsBase := filepath.Join(home, ".local", "share", "mise", "installs", "ruby", "4.0.10", "lib", "ruby", "gems", "4.0.0", "gems")
	gemLibs := []string{
		"activesupport-8.1.4.1",
		"activemodel-8.1.4.1",
		"activerecord-8.1.4.1",
		"i18n-1.15.2",
		"tzinfo-2.0.6",
		"concurrent-ruby-1.3.8",
	}
	var loadPaths []string
	for _, g := range gemLibs {
		lib := filepath.Join(gemsBase, g, "lib")
		if _, err := os.Stat(lib); err == nil {
			loadPaths = append(loadPaths, lib)
		}
	}
	if len(loadPaths) < 3 {
		t.Skipf("ActiveRecord 8.1 gems not found under %s", gemsBase)
	}

	mrb := pure.Open()
	defer mrb.Close()
	comp := pure.NewSubprocessEvalCompiler(orubyc)
	defer comp.Close()
	mrb.SetEvalCompiler(comp)
	setupARPureLoader(mrb, loadPaths)

	code := `
module Gem
  class Version
    include Comparable
    def initialize(v)
      @version = v.to_s
      @segments = @version.split(".").map(&:to_i)
    end
    def self.new(v); v.is_a?(self) ? v : super; end
    def to_s; @version; end
    def <=>(other)
      other = Version.new(other) unless other.is_a?(Version)
      @segments <=> other.instance_variable_get(:@segments)
    end
  end
  def self.path; []; end
  def self.dir; ""; end
  def self.default_dir; ""; end
  def self.loaded_specs; {}; end
end
def gem(*); true; end

require "active_support"
require "active_support/core_ext/object/blank"
require "active_model"
require "active_record"

ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: ":memory:")

ActiveRecord::Schema.define do
  create_table :posts do |t|
    t.string :title, null: false
    t.text :body
    t.timestamps
  end
end

class Post < ActiveRecord::Base
end

p1 = Post.create!(title: "Hello Pure", body: "ActiveRecord 8.1 on ORuby Pure")
p2 = Post.create!(title: "Second", body: "SQLite3 WAL")
c1 = Post.where(title: "Hello Pure").count
events = []
subscription = ActiveSupport::Notifications.subscribe("sql.active_record") do |_, _, _, _, payload|
  events << [payload[:name], payload[:row_count], payload[:affected_rows]]
end
begin
  found = Post.find(p1.id)
  found.update!(body: "Updated body")
ensure
  ActiveSupport::Notifications.unsubscribe(subscription)
end
raise "incorrect load payload: #{events.inspect}" unless events.include?(["Post Load", 1, 0])
raise "incorrect update payload: #{events.inspect}" unless events.include?(["Post Update", 0, 1])
p2.destroy!
[Post.count, found.title, Post.find(p1.id).body, c1]
`

	v, err := mrb.EvalString(code, "ar_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		if re, ok := err.(*pure.RubyError); ok {
			bt := mrb.Call(re.Exception(), "backtrace")
			t.Fatalf("ActiveRecord pure boot failed: %v\nbacktrace: %s", err, mrb.Call(bt, "inspect").String())
		}
		t.Fatalf("ActiveRecord pure boot failed: %v", err)
	}
	if v.Type() != pure.MrbTTArray || v.Len() != 4 {
		t.Fatalf("unexpected result: %v", v)
	}
	if got := mrb.AryEntry(v, 0).Int(); got != 1 {
		t.Fatalf("Post.count = %d, want 1", got)
	}
	if got := mrb.AryEntry(v, 1).String(); got != "Hello Pure" {
		t.Fatalf("found.title = %q, want Hello Pure", got)
	}
	if got := mrb.AryEntry(v, 2).String(); got != "Updated body" {
		t.Fatalf("updated body = %q, want Updated body", got)
	}
	if got := mrb.AryEntry(v, 3).Int(); got != 1 {
		t.Fatalf("where.count = %d, want 1", got)
	}
}
