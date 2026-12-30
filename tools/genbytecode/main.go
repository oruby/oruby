package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/oruby/oruby"
)

// compileToMrb: filename is the source's name in the debug info, which
// backtraces and __FILE__ show: / on Windows too (callers slash it), as MRI
func compileToMrb(mrb *oruby.MrbState, src []byte, filename string, flags uint8) ([]byte, error) {
	c := mrb.MrbCcontextNew()
	defer c.Free()
	c.Filename(filename)
	c.SetNoExec(true)
	c.SetCaptureErrors(true)

	p, err := mrb.ParseString(string(src), c)
	if err != nil {
		return nil, err
	}
	defer p.Free()

	if p.NErr() > 0 {
		var sb strings.Builder
		for i := 0; i < p.NErr(); i++ {
			e := p.ErrorBuffer(i)
			fmt.Fprintf(&sb, "%s:%d:%d: %s\n", filename, e.LineNo, e.Column, e.Message)
		}
		return nil, fmt.Errorf("parse error: %s", sb.String())
	}

	proc, err := mrb.GenerateCode(p)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	if _, err := mrb.DumpIrep(proc.IRep(), flags, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func buildCoreExtOrb(mrb *oruby.MrbState) error {
	dir := filepath.Join("gem", "core_ext", "ruby")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var names []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".rb") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)

	builder := oruby.NewOrbBuilder(oruby.OrbHdrDebugInfo)
	// one line per source: "name size sha256"; the runtime checks the size
	// (its embed.FS listing has it without reading the file), gem/core_ext's
	// tests the hash
	var manifest bytes.Buffer

	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return err
		}
		if len(data) == 0 {
			continue
		}
		mrbBytes, err := compileToMrb(mrb, data, "<internal:core_ext/"+name+">", oruby.MrbDumpDebugInfo|oruby.MrbDumpStatic)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if err := builder.AddEntry(name, oruby.OrbKindMrb, 0, 0644, mrbBytes); err != nil {
			return err
		}
		fmt.Fprintf(&manifest, "%s %d %x\n", name, len(data), sha256.Sum256(data))
	}

	if err := builder.AddEntry("_manifest.txt", oruby.OrbKindAsset, 0, 0644, manifest.Bytes()); err != nil {
		return err
	}
	if err := builder.WriteFile(filepath.Join("gem", "core_ext", "core_ext.orb")); err != nil {
		return err
	}
	return buildRbOrb(mrb)
}

func buildRbOrb(mrb *oruby.MrbState) error {
	var paths []string
	err := filepath.WalkDir("gem", func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		slash := filepath.ToSlash(p)
		if d.IsDir() {
			if slash == "gem/core_ext" || slash == "gem/capi" || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(slash, ".rb") || strings.HasSuffix(slash, "_test.rb") {
			return nil
		}
		paths = append(paths, p)
		return nil
	})
	if err != nil {
		return err
	}
	const arithmeticSequence = "gem/core_ext/ruby/23_step.rb"
	paths = append(paths, filepath.FromSlash(arithmeticSequence),
		// gem/stdlib on pure
		"gem/core_ext/ruby/12_argf.rb", "gem/core_ext/ruby/32_io_buffer.rb", "gem/core_ext/ruby/50_ruby41.rb")
	// MrbOpen's own Ruby (mruby.go evalInternal)
	const orubyInternal = "oruby_internal.rb"
	paths = append(paths, orubyInternal)
	sort.Strings(paths)

	// as gem/stdlib's embeddedSiblings
	drbSiblings := strings.NewReplacer(
		"require_relative 'drb'", "require 'drb/drb'",
		"require_relative 'eq'", "require 'drb/eq'",
		"require_relative 'version'", "require 'drb/version'",
	)

	builder := oruby.NewOrbBuilder(oruby.OrbHdrDebugInfo)
	seen := make(map[string]bool)
	for _, p := range paths {
		data, err := os.ReadFile(p)
		if err != nil || len(data) == 0 {
			continue
		}
		slash := filepath.ToSlash(p)
		if strings.HasPrefix(slash, "gem/stdlib/ruby/drb/") {
			data = []byte(drbSiblings.Replace(string(data)))
		}
		// as gem/stdlib's embeddedSiblings
		if slash == "gem/stdlib/ruby/matrix.rb" {
			data = []byte(strings.ReplaceAll(string(data), `require_relative "matrix/version"`, `require "matrix/version"`))
		}
		sum := fmt.Sprintf("%x", sha256.Sum256(data))
		if seen[sum] {
			continue
		}
		seen[sum] = true
		fn := "<internal:" + filepath.Base(p) + ">"
		if slash == orubyInternal {
			fn = "<internal:oruby>"
		}
		mrbBytes, err := compileToMrb(mrb, data, fn, oruby.MrbDumpDebugInfo|oruby.MrbDumpStatic)
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		key := sum
		if slash == arithmeticSequence {
			key = "core_ext/23_step.rb"
		}
		if err := builder.AddEntry(key, oruby.OrbKindMrb, 0, 0644, mrbBytes); err != nil {
			return err
		}
	}
	return builder.WriteFile(filepath.Join("gem", "rb", "precompiled.orb"))
}

type stdlibFileMeta struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type stdlibManifest struct {
	Prefix             string                    `json:"prefix"`
	Files              map[string]stdlibFileMeta `json:"files"`
	DefaultSpecsPrefix string                    `json:"default_specs_prefix,omitempty"`
	DefaultSpecs       map[string]stdlibFileMeta `json:"default_specs,omitempty"`
	DefaultSpecPaths   map[string]string         `json:"default_spec_paths,omitempty"`
}

func extractDefaultSpecPaths(specMrb *oruby.MrbState, data []byte, fullPath, specName string, out map[string]string) {
	c := specMrb.MrbCcontextNew()
	defer c.Free()
	c.Filename(fullPath)
	c.SetCaptureErrors(true)
	v, err := specMrb.LoadBytesCxt(data, c)
	if err != nil || v.IsNil() {
		specMrb.ExcClear()
		return
	}
	rpVal, err1 := specMrb.Funcall(v, specMrb.Intern("require_paths"))
	flVal, err2 := specMrb.Funcall(v, specMrb.Intern("files"))
	if err1 != nil || err2 != nil {
		specMrb.ExcClear()
		return
	}
	var reqPaths, files []string
	if rpElems, ok := specMrb.AotArySlice(rpVal); ok {
		for _, el := range rpElems {
			if b, sok := specMrb.AotStringBytes(el); sok {
				reqPaths = append(reqPaths, string(b)+"/")
			}
		}
	}
	if flElems, ok := specMrb.AotArySlice(flVal); ok {
		for _, el := range flElems {
			if b, sok := specMrb.AotStringBytes(el); sok {
				files = append(files, string(b))
			}
		}
	}
	newFormat := false
	for _, rp := range reqPaths {
		for _, f := range files {
			if strings.HasPrefix(f, rp) {
				newFormat = true
				break
			}
		}
		if newFormat {
			break
		}
	}
	for _, f := range files {
		if newFormat {
			matched := false
			for _, rp := range reqPaths {
				if strings.HasPrefix(f, rp) {
					f = f[len(rp):]
					matched = true
					break
				}
			}
			if !matched {
				if strings.Contains(f, "/") || !(strings.HasSuffix(f, ".bundle") || strings.HasSuffix(f, ".so") || strings.HasSuffix(f, ".dll")) {
					continue
				}
			}
		}
		if strings.HasPrefix(f, "rubygems/") {
			continue
		}
		out[f] = specName
		base := f
		for _, ext := range []string{".rb", ".bundle", ".so", ".dll"} {
			if strings.HasSuffix(base, ext) {
				base = base[:len(base)-len(ext)]
				break
			}
		}
		out[base] = specName
	}
}

func buildStdlibOrb(mrb *oruby.MrbState, dir, outPath string) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		realDir = absDir
	}

	var rels []string
	rgRb := filepath.Join(realDir, "rubygems.rb")
	if st, err := os.Stat(rgRb); err == nil && !st.IsDir() {
		rels = append(rels, "rubygems.rb")
	}
	rgDir := filepath.Join(realDir, "rubygems")
	if st, err := os.Stat(rgDir); err == nil && st.IsDir() {
		err = filepath.WalkDir(rgDir, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if !d.IsDir() && strings.HasSuffix(d.Name(), ".rb") {
				rel, rerr := filepath.Rel(realDir, p)
				if rerr != nil {
					return rerr
				}
				rels = append(rels, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	sort.Strings(rels)

	builder := oruby.NewOrbBuilder(oruby.OrbHdrDebugInfo)
	manifest := stdlibManifest{
		Prefix: filepath.ToSlash(realDir),
		Files:  make(map[string]stdlibFileMeta, len(rels)),
	}

	for _, rel := range rels {
		fullPath := filepath.Join(realDir, filepath.FromSlash(rel))
		data, err := os.ReadFile(fullPath)
		if err != nil {
			return err
		}
		mrbBytes, err := compileToMrb(mrb, data, filepath.ToSlash(fullPath), oruby.MrbDumpDebugInfo)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		if err := builder.AddEntry(rel, oruby.OrbKindMrb, 0, 0644, mrbBytes); err != nil {
			return err
		}
		manifest.Files[rel] = stdlibFileMeta{
			Size:   int64(len(data)),
			SHA256: fmt.Sprintf("%x", sha256.Sum256(data)),
		}
	}

	defaultSpecsDir := filepath.Join(filepath.Dir(realDir), "gems", filepath.Base(realDir), "specifications", "default")
	if st, err := os.Stat(defaultSpecsDir); err == nil && st.IsDir() {
		realSpecDir, err := filepath.EvalSymlinks(defaultSpecsDir)
		if err != nil {
			realSpecDir = defaultSpecsDir
		}
		specEntries, err := os.ReadDir(realSpecDir)
		if err != nil {
			return err
		}
		var specNames []string
		for _, se := range specEntries {
			if !se.IsDir() && strings.HasSuffix(se.Name(), ".gemspec") {
				specNames = append(specNames, se.Name())
			}
		}
		sort.Strings(specNames)
		manifest.DefaultSpecsPrefix = filepath.ToSlash(realSpecDir)
		manifest.DefaultSpecs = make(map[string]stdlibFileMeta, len(specNames))
		manifest.DefaultSpecPaths = make(map[string]string, len(specNames)*4)
		specMrb, serr := oruby.NewCore()
		if serr == nil {
			defer specMrb.Close()
			_, _ = specMrb.LoadString(`
module Gem
  class Specification
    attr_accessor :require_paths, :files
    def initialize
      @require_paths = ["lib"]
      @files = []
      yield self if block_given?
    end
    def method_missing(*); nil; end
  end
end`)
		}
		for _, name := range specNames {
			fullSpecPath := filepath.Join(realSpecDir, name)
			data, err := os.ReadFile(fullSpecPath)
			if err != nil {
				return err
			}
			mrbBytes, err := compileToMrb(mrb, data, filepath.ToSlash(fullSpecPath), oruby.MrbDumpDebugInfo)
			if err != nil {
				return fmt.Errorf("default_specs/%s: %w", name, err)
			}
			if err := builder.AddEntry("default_specs/"+name, oruby.OrbKindMrb, 0, 0644, mrbBytes); err != nil {
				return err
			}
			manifest.DefaultSpecs[name] = stdlibFileMeta{
				Size:   int64(len(data)),
				SHA256: fmt.Sprintf("%x", sha256.Sum256(data)),
			}
			if specMrb != nil {
				extractDefaultSpecPaths(specMrb, data, fullSpecPath, name, manifest.DefaultSpecPaths)
			}
		}
	}

	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	if err := builder.AddEntry("_manifest.json", oruby.OrbKindAsset, 0, 0644, manifestJSON); err != nil {
		return err
	}
	return builder.WriteFile(outPath)
}

func buildStdlibExtraOrb(mrb *oruby.MrbState, dir, outPath string) error {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	realDir, err := filepath.EvalSymlinks(absDir)
	if err != nil {
		realDir = absDir
	}
	rootDir := filepath.Dir(realDir)
	verName := filepath.Base(realDir)

	var rels []string
	err = filepath.WalkDir(realDir, func(p string, d fs.DirEntry, werr error) error {
		if werr != nil {
			return werr
		}
		relFromDir, rerr := filepath.Rel(realDir, p)
		if rerr != nil {
			return rerr
		}
		slashDir := filepath.ToSlash(relFromDir)
		if d.IsDir() {
			if slashDir == "rubygems" || strings.Contains(slashDir, "-darwin") || strings.Contains(slashDir, "-linux") {
				return filepath.SkipDir
			}
			return nil
		}
		if slashDir == "rubygems.rb" || !strings.HasSuffix(slashDir, ".rb") {
			return nil
		}
		rel, rerr := filepath.Rel(rootDir, p)
		if rerr != nil {
			return rerr
		}
		rels = append(rels, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return err
	}

	bundledGemsDir := filepath.Join(rootDir, "gems", verName, "gems")
	if st, serr := os.Stat(bundledGemsDir); serr == nil && st.IsDir() {
		err = filepath.WalkDir(bundledGemsDir, func(p string, d fs.DirEntry, werr error) error {
			if werr != nil {
				return werr
			}
			if d.IsDir() || !strings.HasSuffix(d.Name(), ".rb") {
				return nil
			}
			rel, rerr := filepath.Rel(rootDir, p)
			if rerr != nil {
				return rerr
			}
			rels = append(rels, filepath.ToSlash(rel))
			return nil
		})
		if err != nil {
			return err
		}
	}
	sort.Strings(rels)

	builder := oruby.NewOrbBuilder(oruby.OrbHdrDebugInfo)
	manifest := stdlibManifest{
		Prefix: filepath.ToSlash(rootDir),
		Files:  make(map[string]stdlibFileMeta, len(rels)),
	}
	for _, rel := range rels {
		fullPath := filepath.Join(rootDir, filepath.FromSlash(rel))
		data, err := os.ReadFile(fullPath)
		if err != nil {
			continue
		}
		mrbBytes, err := compileToMrb(mrb, data, filepath.ToSlash(fullPath), oruby.MrbDumpDebugInfo)
		if err != nil {
			log.Printf("warning: skipped %s: %v", rel, err)
			continue
		}
		if err := builder.AddEntry(rel, oruby.OrbKindMrb, 0, 0644, mrbBytes); err != nil {
			return err
		}
		manifest.Files[rel] = stdlibFileMeta{
			Size:   int64(len(data)),
			SHA256: fmt.Sprintf("%x", sha256.Sum256(data)),
		}
	}
	manifestJSON, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	if err := builder.AddEntry("_manifest.json", oruby.OrbKindAsset, 0, 0644, manifestJSON); err != nil {
		return err
	}
	return builder.WriteFile(outPath)
}

func main() {
	coreExt := flag.Bool("core-ext", false, "compile gem/core_ext/ruby/*.rb into gem/core_ext/core_ext.orb")
	stdlibDir := flag.String("stdlib-dir", "", "stdlib directory (e.g. lib/oruby/4.1.0)")
	stdlibExtra := flag.Bool("stdlib-extra", false, "compile non-rubygems stdlib .rb files into -out")
	outFile := flag.String("out", "", "output .orb file path for -stdlib-dir")
	flag.Parse()

	if !*coreExt && (*stdlibDir == "" || *outFile == "") {
		log.Fatal("usage: genbytecode -core-ext | [-stdlib-extra] -stdlib-dir DIR -out FILE")
	}

	mrb, err := oruby.NewCore()
	if err != nil {
		log.Fatalf("oruby.NewCore: %v", err)
	}
	defer mrb.Close()

	if *coreExt {
		if err := buildCoreExtOrb(mrb); err != nil {
			log.Fatalf("buildCoreExtOrb: %v", err)
		}
	}
	if *stdlibDir != "" {
		if *stdlibExtra {
			if err := buildStdlibExtraOrb(mrb, *stdlibDir, *outFile); err != nil {
				log.Fatalf("buildStdlibExtraOrb: %v", err)
			}
		} else if err := buildStdlibOrb(mrb, *stdlibDir, *outFile); err != nil {
			log.Fatalf("buildStdlibOrb: %v", err)
		}
	}
}
