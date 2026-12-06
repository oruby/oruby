package main

import (
	"bufio"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"go/format"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/compiler"
	"github.com/oruby/oruby/pure"
)

type ibisSnapshot struct {
	Version     int                      `json:"version"`
	Definitions []ibisSnapshotDefinition `json:"definitions"`
	Bodies      map[string]string        `json:"rite_base64_by_sha256"`
}

type ibisSnapshotDefinition struct {
	Name               string               `json:"name"`
	Superclass         string               `json:"superclass"`
	Ancestors          []string             `json:"ancestors"`
	SingletonAncestors []string             `json:"singleton_ancestors"`
	Methods            []ibisSnapshotMethod `json:"instance_methods"`
	SingletonMethods   []ibisSnapshotMethod `json:"singleton_methods"`
}

type ibisSnapshotMethod struct {
	Name         string `json:"name"`
	OriginalName string `json:"original_name"`
	Kind         string `json:"kind"`
	Visibility   string `json:"visibility"`
	Environment  bool   `json:"environment"`
	Body         string `json:"body"`
}

func parseCallProfileSelectors(path string, topN int) ([]string, error) {
	if topN <= 0 {
		topN = 100
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	type item struct {
		sel   string
		count float64
	}
	var items []item
	seen := make(map[string]bool)
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		fields := strings.Fields(line)
		if len(fields) != 3 || fields[1] != "[vm]" {
			continue
		}
		cnt, err := strconv.ParseFloat(fields[0], 64)
		if err != nil || cnt <= 0 {
			continue
		}
		raw := fields[2]
		var sel string
		if rest, ok := strings.CutPrefix(raw, "#<Class:"); ok {
			owner, method, ok2 := strings.Cut(rest, ">#")
			if !ok2 || owner == "" || method == "" || strings.HasPrefix(owner, "0x") || strings.Contains(owner, "#<") {
				continue
			}
			sel = owner + "." + method
		} else {
			if strings.HasPrefix(raw, "#<") || !strings.Contains(raw, "#") {
				continue
			}
			sel = raw
		}
		if !seen[sel] {
			seen[sel] = true
			items = append(items, item{sel: sel, count: cnt})
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	slices.SortStableFunc(items, func(a, b item) int {
		if a.count > b.count {
			return -1
		}
		if a.count < b.count {
			return 1
		}
		return strings.Compare(a.sel, b.sel)
	})
	if len(items) > topN {
		items = items[:topN]
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.sel
	}
	return out, nil
}

func splitSnapshotSelector(selector string) (owner, name string, singleton, ok bool) {
	if owner, name, ok = strings.Cut(selector, "#"); ok && owner != "" && name != "" {
		return owner, name, false, true
	}
	if owner, name, ok = strings.Cut(selector, "."); ok && owner != "" && name != "" {
		return owner, name, true, true
	}
	return "", "", false, false
}

func generateIbisSnapshot(mrb *oruby.MrbState, path, tfPath, out string, selectors []string) error {
	in, err := os.Open(path)
	if err != nil {
		return err
	}
	defer in.Close()
	var snapshot ibisSnapshot
	if err := json.NewDecoder(in).Decode(&snapshot); err != nil {
		return err
	}
	if snapshot.Version != 1 {
		return fmt.Errorf("unsupported Ibis snapshot version %d", snapshot.Version)
	}
	var tf pure.TypeFeedback
	if tfPath != "" {
		data, err := os.ReadFile(tfPath)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &tf); err != nil {
			return err
		}
	}
	defsByName := make(map[string]ibisSnapshotDefinition, len(snapshot.Definitions))
	for _, def := range snapshot.Definitions {
		defsByName[def.Name] = def
	}
	findOwnMethod := func(list []ibisSnapshotMethod, name string) (ibisSnapshotMethod, bool) {
		for _, m := range list {
			if m.Name == name {
				return m, true
			}
		}
		return ibisSnapshotMethod{}, false
	}
	resolveSelector := func(selector string) (actualSel string, m ibisSnapshotMethod, ok bool) {
		owner, name, isSingleton, valid := splitSnapshotSelector(selector)
		if !valid {
			return "", ibisSnapshotMethod{}, false
		}
		def, exists := defsByName[owner]
		if !exists {
			return "", ibisSnapshotMethod{}, false
		}
		if !isSingleton {
			if m, found := findOwnMethod(def.Methods, name); found && m.Kind == "ruby" {
				return owner + "#" + name, m, true
			}
			for _, anc := range def.Ancestors {
				if anc == "" || anc == owner {
					continue
				}
				if adef, aok := defsByName[anc]; aok {
					if m, found := findOwnMethod(adef.Methods, name); found && m.Kind == "ruby" {
						return anc + "#" + name, m, true
					}
				}
			}
			return "", ibisSnapshotMethod{}, false
		}
		if m, found := findOwnMethod(def.SingletonMethods, name); found && m.Kind == "ruby" {
			return owner + "." + name, m, true
		}
		for _, anc := range def.SingletonAncestors {
			if anc == "" {
				continue
			}
			if adef, aok := defsByName[anc]; aok {
				if m, found := findOwnMethod(adef.Methods, name); found && m.Kind == "ruby" {
					return anc + "#" + name, m, true
				}
			}
		}
		cur := def.Superclass
		for cur != "" {
			sdef, sok := defsByName[cur]
			if !sok {
				break
			}
			if m, found := findOwnMethod(sdef.SingletonMethods, name); found && m.Kind == "ruby" {
				return cur + "." + name, m, true
			}
			cur = sdef.Superclass
		}
		return "", ibisSnapshotMethod{}, false
	}

	hasDedicatedFastInvoker := map[string]bool{
		"ActionView::OutputBuffer#safe_append=":      true,
		"ActionView::OutputBuffer#safe_concat":       true,
		"ActionView::OutputBuffer#append=":           true,
		"ActionView::OutputBuffer#concat":            true,
		"ActionView::OutputBuffer#<<":                true,
		"ActionView::OutputBuffer#safe_expr_append=": true,
		"String#blank?":                              true,
		"String#present?":                            true,
		"String#html_safe?":                          true,
		"String#html_safe":                           true,
		"NilClass#present?":                          true,
		"ActiveSupport::SafeBuffer#html_safe?":       true,
		"Concurrent::Map#[]":                         true,
		"Concurrent::Map#[]=":                        true,
		"Concurrent::Map#get":                        true,
		"Concurrent::Map#put":                        true,
		"ActionDispatch::Request#get_header":         true,
		"ActionDispatch::Request#set_header":         true,
		"ActionDispatch::Request#fetch_header":       true,
		"Rack::Request#get_header":                   true,
		"Rack::Headers#[]":                           true,
		"Rack::Headers#[]=":                          true,
		"Rack::Headers#downcase_key":                 true,
		"ERB::Util.unwrapped_html_escape":            true,
	}

	methods := make(map[string]ibisSnapshotMethod)
	var resolvedSelectors []string
	for _, selector := range selectors {
		if _, _, _, ok := splitSnapshotSelector(selector); !ok {
			return fmt.Errorf("invalid Ibis snapshot method %q (use Owner#method or Owner.method)", selector)
		}
		if actual, m, ok := resolveSelector(selector); ok {
			if _, exists := methods[actual]; !exists {
				methods[actual] = m
				resolvedSelectors = append(resolvedSelectors, actual)
			}
		} else if _, exists := methods[selector]; !exists {
			methods[selector] = ibisSnapshotMethod{}
			resolvedSelectors = append(resolvedSelectors, selector)
		}
	}
	selectors = resolvedSelectors

	vm := pure.Open()
	defer vm.Close()
	selectors = slices.Sorted(slices.Values(selectors))
	selectors = slices.Compact(selectors)
	var imports, installs strings.Builder
	for _, selector := range selectors {
		method := methods[selector]
		if method.Kind != "ruby" || (method.Visibility != "public" && method.Visibility != "private") || method.Environment || method.OriginalName != method.Name {
			fmt.Fprintf(os.Stderr, "Ibis snapshot: skipping %s (no eligible captured method)\n", selector)
			continue
		}
		body, err := base64.StdEncoding.DecodeString(snapshot.Bodies[method.Body])
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(body)) != method.Body {
			return fmt.Errorf("Ibis snapshot: invalid RITE image for %s", selector)
		}
		isLeaf, err := vm.AotSnapshotLeafSupported(body)
		if err != nil {
			return fmt.Errorf("Ibis snapshot: reading %s: %w", selector, err)
		}
		var chain pure.AotSnapshotChainSpec
		if !isLeaf {
			chain, err = vm.AotReadSnapshotChain(body)
			if err != nil {
				return fmt.Errorf("Ibis snapshot: reading %s: %w", selector, err)
			}
		}

		owner, _, isSingleton, _ := splitSnapshotSelector(selector)
		// A selection change only adds or removes packages. Neither ordering
		// nor changes to the captured body affect a selected method's path.
		pkg := fmt.Sprintf("m%x", sha256.Sum256([]byte(selector)))
		var code string
		var install string
		if !isSingleton && isLeaf && method.Visibility == "public" {
			comp := compiler.New(compiler.Options{PackageName: pkg, Runtime: compiler.RuntimePure})
			code, err = comp.CompileBytecode(mrb, body)
			install = fmt.Sprintf("initSymbols(mrb)\nreturn mrb.AotAttachSnapshotLeaf(%q, %q, captured, IRep_0)", owner, method.Name)
		} else if !isSingleton && chain != (pure.AotSnapshotChainSpec{}) && method.Visibility == "public" {
			code, err = generateSnapshotChain(pkg, chain)
			install = fmt.Sprintf("return installChain(mrb, %q, %q, direct)", owner, method.Name)
		} else if specCode, minArity, maxArity, acceptsKw, acceptsBlock, specOK, specErr := compiler.CompileSpecializedSnapshot(pkg, owner, method.Name, isSingleton, vm, body, tf.Methods[selector]); specErr != nil {
			return fmt.Errorf("Ibis snapshot: specializing %s: %w", selector, specErr)
		} else if specOK {
			code = specCode
			install = fmt.Sprintf("initSymbols(mrb)\nreturn mrb.AotAttachSnapshotSpec(%q, %q, %v, %d, %d, %v, %v, captured, SpecRun)", owner, method.Name, isSingleton, minArity, maxArity, acceptsKw, acceptsBlock)
		} else if tfPath != "" && hasDedicatedFastInvoker[selector] {
			fmt.Fprintf(os.Stderr, "Ibis snapshot: skipping %s (handled by dedicated Go invoker)\n", selector)
			continue
		} else {
			comp := compiler.New(compiler.Options{PackageName: pkg, Runtime: compiler.RuntimePure})
			code, err = comp.CompileBytecode(mrb, body)
			if isSingleton {
				install = fmt.Sprintf("initSymbols(mrb)\nreturn mrb.AotAttachSnapshotSingletonMethod(%q, %q, captured, IRep_0)", owner, method.Name)
			} else {
				install = fmt.Sprintf("initSymbols(mrb)\nreturn mrb.AotAttachSnapshotMethod(%q, %q, captured, IRep_0)", owner, method.Name)
			}
		}
		if err != nil {
			return fmt.Errorf("Ibis snapshot: generating %s: %w", selector, err)
		}
		pkgDir := filepath.Join(out, "snapshot", pkg)
		if err := os.MkdirAll(pkgDir, 0o755); err != nil {
			return err
		}
		wrapper := fmt.Sprintf(`// Code generated by orubyc. DO NOT EDIT.

package %s

import (
    _ "embed"
    "github.com/oruby/oruby/pure"
)

//go:embed method.mrb
var captured []byte

// Install attaches the generated body for %q if the live definition matches.
func Install(mrb *pure.MrbState, direct bool) (bool, error) {
    %s
}
`, pkg, selector, install)
		wrapperCode, err := format.Source([]byte(wrapper))
		if err != nil {
			return err
		}
		for name, data := range map[string][]byte{"install.go": wrapperCode, "generated.go": []byte(code), "method.mrb": body} {
			if err := os.WriteFile(filepath.Join(pkgDir, name), data, 0o644); err != nil {
				return err
			}
		}
		fmt.Fprintf(&imports, "%q\n", generatedModulePath+"/main/snapshot/"+pkg)
		fmt.Fprintf(&installs, "if _, err := %s.Install(mrb, direct); err != nil { return err }\n", pkg)
		fmt.Fprintf(os.Stderr, "Ibis snapshot: generated %s\n", selector)
	}
	code, err := format.Source(fmt.Appendf(nil, `// Code generated by orubyc. DO NOT EDIT.

package main

import (
    "os"

    "github.com/oruby/oruby/pure"
    %s
)

func init() {
    pure.LazyGem("ibis/snapshot_methods", func(mrb *pure.MrbState) any {
        direct := os.Getenv("IBIS_SNAPSHOT_DIRECT") == "1"
        _ = direct
        %s
        return nil
    })
}
`, imports.String(), installs.String()))
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "ibis_snapshot.go"), code, 0o644)
}
