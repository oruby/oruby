//go:build oruby_pure

package rack_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "github.com/oruby/oruby/gem/stdlib"
	"github.com/oruby/oruby/pure"
)

func setupPureGemLoader(mrb *pure.MrbState, loadPaths []string) {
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
		if loaded[req] {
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

func TestActionControllerAPIPure(t *testing.T) {
	orubyc := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	home, _ := os.UserHomeDir()
	gemsBase := filepath.Join(home, ".local", "share", "mise", "installs", "ruby", "4.0.10", "lib", "ruby", "gems", "4.0.0", "gems")
	gemLibs := []string{
		"rack-3.2.8",
		"rack-test-2.3.0",
		"rack-session-2.1.2",
		"builder-3.3.0",
		"activesupport-8.1.4.1",
		"activemodel-8.1.4.1",
		"actionpack-8.1.4.1",
		"actionview-8.1.4.1",
		"i18n-1.15.2",
		"tzinfo-2.0.6",
		"concurrent-ruby-1.3.8",
		"rails-html-sanitizer-1.7.2",
		"rails-dom-testing-2.3.0",
		"loofah-2.25.3",
		"crass-1.0.8",
		"erubi-1.13.1",
	}
	var loadPaths []string
	for _, g := range gemLibs {
		lib := filepath.Join(gemsBase, g, "lib")
		if _, err := os.Stat(lib); err == nil {
			loadPaths = append(loadPaths, lib)
		}
	}
	if len(loadPaths) < 4 {
		t.Skipf("Rails 8.1 gems not found under %s", gemsBase)
	}

	mrb := pure.Open()
	defer mrb.Close()
	comp := pure.NewSubprocessEvalCompiler(orubyc)
	defer comp.Close()
	mrb.SetEvalCompiler(comp)
	setupPureGemLoader(mrb, loadPaths)

	code := `
module Nokogiri
  VERSION = "1.19.7"
  def self.uses_gumbo?; false; end
  module XML
    class Node; end
    class Document < Node; end
    class DocumentFragment < Node; end
    class Element < Node; end
    class Text < Node; end
    class CDATA < Text; end
    class Comment < Node; end
    module SAX
      class Document; end
    end
  end
  module HTML4
    class Document < XML::Document; end
    class DocumentFragment < XML::DocumentFragment; end
  end
  HTML = HTML4
end
$LOADED_FEATURES << "nokogiri.rb" if defined?($LOADED_FEATURES)
def (Kernel).require_with_nokogiri_stub(name); end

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

require "rack"
require "active_support"
require "active_support/core_ext/object/blank"
require "active_model"
require "action_controller"
require "action_controller/api"

class PostsController < ActionController::API
  def index
    render json: { status: "ok", items: [1, 2, 3] }
  end
end

env = {
  "REQUEST_METHOD" => "GET",
  "SCRIPT_NAME" => "",
  "PATH_INFO" => "/posts",
  "QUERY_STRING" => "",
  "SERVER_NAME" => "localhost",
  "SERVER_PORT" => "80",
  "rack.url_scheme" => "http",
  "rack.input" => StringIO.new(""),
}

status, headers, body = PostsController.action(:index).call(env)
chunks = []
body.each { |c| chunks << c }
body.close if body.respond_to?(:close)
[status, headers["content-type"] || headers["Content-Type"], chunks.join]
`

	v, err := mrb.EvalString(code, "ap_test.rb", 1, mrb.TopSelf(), mrb.ObjectClass())
	if err != nil {
		if re, ok := err.(*pure.RubyError); ok {
			bt := mrb.Call(re.Exception(), "backtrace")
			t.Fatalf("ActionController::API pure boot failed: %v\nbacktrace: %s", err, mrb.Call(bt, "inspect").String())
		}
		t.Fatalf("ActionController::API pure boot failed: %v", err)
	}
	if v.Type() != pure.MrbTTArray || v.Len() != 3 {
		t.Fatalf("unexpected result: %v", v)
	}
	status := mrb.AryEntry(v, 0).Int()
	ct := mrb.AryEntry(v, 1).String()
	body := mrb.AryEntry(v, 2).String()
	if status != 200 || !strings.Contains(ct, "application/json") || body != `{"status":"ok","items":[1,2,3]}` {
		t.Fatalf("unexpected HTTP response: status=%d ct=%q body=%q", status, ct, body)
	}
}
