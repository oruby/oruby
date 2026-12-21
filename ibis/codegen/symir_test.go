package codegen

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"github.com/oruby/oruby/ibis/snapshot"
	"github.com/oruby/oruby/pure"
)

func TestSymIRMultiPathAndGuards(t *testing.T) {
	// def badge(flag)
	//   if flag
	//     "yes"
	//   else
	//     "no"
	//   end
	// end
	// Byte offsets:
	// 0: ENTER(1 arg) (len 4, next 4)
	// 4: JMPNOT R1, +6 -> target 13 (len 4, next 8? wait: JMPNOT is 4 bytes? Let's encode with pure or check actual offset)
	// Easier: compile real Ruby via pure.MrbOpen()!
	vm := pure.MrbOpen()
	defer vm.Close()
	method := compiledTestMethod(t, vm, `
		class SymTestHelper
			def badge(flag)
				if flag
					"yes"
				else
					"no"
				end
			end
		end
	`, "SymTestHelper", "badge")

	summary := AnalyzeMethod(vm, method)
	if summary == nil {
		t.Fatal("AnalyzeMethod returned nil")
	}
	if summary.Arity != 1 {
		t.Fatalf("Arity = %d, want 1", summary.Arity)
	}
	if len(summary.CFG.Blocks) < 3 {
		t.Fatalf("expected >= 3 CFG blocks, got %d", len(summary.CFG.Blocks))
	}
	if len(summary.Paths) != 2 {
		t.Fatalf("Paths = %d, want 2", len(summary.Paths))
	}
	if !summary.Effects.RequestIndependent() {
		t.Fatalf("expected RequestIndependent=true, got %+v", summary.Effects)
	}
	if _, ok := summary.SingleReturn(); ok {
		t.Fatal("multi-path method should not report SingleReturn")
	}
}

func TestSymIRLocalVarStringAndContentTag(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	strMethod := compiledTestMethod(t, vm, `
		class SymLocalHelper
			def greeting(name)
				prefix = "Hello, "
				suffix = "!"
				prefix + name + suffix
			end
		end
	`, "SymLocalHelper", "greeting")

	// Wait: `prefix + name + suffix` compiles to OpADD or OpSTRCAT depending on string interpolation:
	interpMethod := compiledTestMethod(t, vm, `
		class SymInterpHelper
			def greeting(name)
				prefix = "Hello, "
				"#{prefix}#{name}!"
			end
		end
	`, "SymInterpHelper", "greeting")

	_ = strMethod
	s := AnalyzeMethod(vm, interpMethod)
	if s == nil || !s.IsPureStringExpr(1) {
		t.Fatalf("expected IsPureStringExpr(1) with local variable, got %+v", s)
	}

	tagMethod := compiledTestMethod(t, vm, `
		class SymTagHelper
			def pill(label)
				cls = "pill"
				content_tag(:span, label, class: cls)
			end
		end
	`, "SymTagHelper", "pill")

	ts := AnalyzeMethod(vm, tagMethod)
	if ts == nil || !ts.IsContentTagWrapper(1) {
		t.Fatalf("expected IsContentTagWrapper(1) with local variable, got %+v", ts)
	}
}

func TestSymIREffectsRequestDependent(t *testing.T) {
	vm := pure.MrbOpen()
	defer vm.Close()

	reqMethod := compiledTestMethod(t, vm, `
		class SymReqHelper
			def active_class(target)
				request.path == target ? "active" : ""
			end
		end
	`, "SymReqHelper", "active_class")

	s := AnalyzeMethod(vm, reqMethod)
	if s == nil {
		t.Fatal("AnalyzeMethod returned nil")
	}
	if s.Effects.RequestIndependent() || !s.Effects.ReadsRequest {
		t.Fatalf("expected ReadsRequest=true and RequestIndependent=false, got %+v", s.Effects)
	}

	ivarMethod := compiledTestMethod(t, vm, `
		class SymIvarHelper
			def title_or_default
				@title || "Untitled"
			end
		end
	`, "SymIvarHelper", "title_or_default")

	si := AnalyzeMethod(vm, ivarMethod)
	if si == nil {
		t.Fatal("AnalyzeMethod returned nil")
	}
	if si.Effects.RequestIndependent() || !si.Effects.ReadsIvar {
		t.Fatalf("expected ReadsIvar=true and RequestIndependent=false, got %+v", si.Effects)
	}

	adminGuard := compiledTestMethod(t, vm, `
		class AdminGuardController
			def ensure_system_admin
				unless Current.user&.system?
					redirect_to "/"
				end
			end
		end
	`, "AdminGuardController", "ensure_system_admin")

	sg := AnalyzeMethod(vm, adminGuard)
	if sg == nil {
		t.Fatal("AnalyzeMethod returned nil for adminGuard")
	}
	if sg.Effects.RequestIndependent() || !sg.Effects.ReadsRequest {
		t.Fatalf("expected ReadsRequest=true and RequestIndependent=false for ensure_system_admin, got %+v", sg.Effects)
	}
}

func compiledTestMethod(t *testing.T, vm *pure.MrbState, src, className, methodName string) snapshot.Method {
	t.Helper()
	orubyc := filepath.Join("..", "..", "bin", "orubyc")
	if _, err := os.Stat(orubyc); err != nil {
		t.Skipf("bin/orubyc not built: %v", err)
	}
	sub := pure.NewSubprocessEvalCompiler(orubyc)
	defer sub.Close()
	vm.SetEvalCompiler(sub)
	if _, err := vm.EvalString(src, "sym_test.rb", 1, vm.TopSelf(), nil); err != nil {
		t.Fatalf("EvalString: %v", err)
	}
	cls := vm.ClassGet(className)
	if cls == nil {
		t.Fatalf("missing class %s", className)
	}
	m, owner := vm.FindMethod(cls, vm.Intern(methodName))
	if owner == nil || m.Proc == nil || m.Proc.Irep() == nil {
		t.Fatalf("missing Ruby method %s#%s", className, methodName)
	}
	rite := pure.DumpIrep(vm, m.Proc.Irep(), pure.DumpDebugInfo, "")
	return snapshot.Method{
		Name:  methodName,
		Owner: className,
		RITE:  base64.StdEncoding.EncodeToString(rite),
	}
}
