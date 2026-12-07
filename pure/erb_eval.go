package pure

import (
	"regexp"
	"strconv"
	"strings"
)

const AotERBMethodPlaceholder = "__oruby_erb_template__"

// Action View derives the method name from the template path, a process-local
// hash and an object ID. Only the declared name may vary between builds.
var erbMethodHeader = regexp.MustCompile(`\A(?:[ \t]*#[^\n]*\n)*[ \t]*def[ \t]+(_[a-z_]+_erb___?[0-9]+_[0-9]+)\(`)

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

// AotERBKey matches the entire normalized source including its location.
func AotERBKey(canonical, file string, line int) string {
	return file + "\x00" + strconv.Itoa(max(line, 1)) + "\x00" + canonical
}

// AotSetCompiledERB installs the generated template definitions.
func (mrb *MrbState) AotSetCompiledERB(templates map[string]AotFunc) {
	mrb.compiledERB = templates
}
