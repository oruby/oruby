package pure

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
)

const AotERBMethodPlaceholder = "__oruby_erb_template__"

// Action View derives the method name from the template path, a process-local
// hash and an object ID. Only the declared name may vary between builds.
var erbMethodHeader = regexp.MustCompile(`\A(?:[ \t]*#[^\n]*\n)*[ \t]*def[ \t]+(_[a-z0-9_]+_erb___?[0-9]+_[0-9]+)\(`)

// AotNormalizeERB returns a template's source with a stable declaration name,
// and the original name to use when defining the method.
func AotNormalizeERB(src, file string) (canonical, method string, ok bool) {
	if !strings.HasSuffix(file, ".erb") {
		return "", "", false
	}
	loc := erbMethodHeader.FindStringSubmatchIndex(src)
	if loc == nil {
		return "", "", false
	}
	start, end := loc[2], loc[3]
	return src[:start] + AotERBMethodPlaceholder + src[end:], src[start:end], true
}

// AotERBKey matches the entire normalized source including its location:
// the source by its SHA-256, so the binary need not carry every template's
// source as a key.
func AotERBKey(canonical, file string, line int) string {
	sum := sha256.Sum256([]byte(canonical))
	return file + "\x00" + strconv.Itoa(max(line, 1)) + "\x00" + hex.EncodeToString(sum[:])
}

// AotSetCompiledERB installs the generated template definitions.
func (mrb *MrbState) AotSetCompiledERB(templates map[string]AotFunc) {
	mrb.compiledERB = templates
}
