package stdlib

import (
	"embed"
	"strings"
)

// Libraries embedded with a directory of their own (ruby/drb, ruby/matrix):
// each file there is a feature ("drb/eq", "matrix/version").
var embeddedLibDirs = []string{"drb", "matrix"}

// embeddedSiblings rewrites the require_relative lines of those libraries into
// requires of the sibling's feature, since an embedded file has no path to be
// relative to. tools/genbytecode applies the same rewrite, so that the
// precompiled bytecode (keyed by source digest) is found.
var embeddedSiblings = map[string]*strings.Replacer{
	"drb": strings.NewReplacer(
		"require_relative 'drb'", "require 'drb/drb'",
		"require_relative 'eq'", "require 'drb/eq'",
		"require_relative 'version'", "require 'drb/version'",
	),
	"matrix": strings.NewReplacer(`require_relative "matrix/version"`, `require "matrix/version"`),
}

// embeddedSource is the source of feature name as embedded files load it.
func embeddedSource(fsys embed.FS, name string) ([]byte, error) {
	// ruby/mri: the release's own files (scripts/gen_release_libs.rb)
	src, err := fsys.ReadFile("ruby/mri/" + name + ".rb")
	if err != nil {
		src, err = fsys.ReadFile("ruby/" + name + ".rb")
	}
	if err != nil {
		return nil, err
	}
	lib, _, _ := strings.Cut(name, "/")
	if r := embeddedSiblings[lib]; r != nil {
		src = []byte(r.Replace(string(src)))
	}
	return src, nil
}

// embeddedDirFeatures lists the features in the libraries' directories.
func embeddedDirFeatures(fsys embed.FS) []string {
	var out []string
	for _, dir := range embeddedLibDirs {
		files, err := fsys.ReadDir("ruby/" + dir)
		if err != nil {
			panic(err)
		}
		for _, f := range files {
			if strings.HasSuffix(f.Name(), ".rb") {
				out = append(out, dir+"/"+strings.TrimSuffix(f.Name(), ".rb"))
			}
		}
	}
	return out
}
