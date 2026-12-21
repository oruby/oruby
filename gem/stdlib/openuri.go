//go:build !oruby_slim && !oruby_pure

package stdlib

import (
	"github.com/oruby/oruby"
)

// initOpenURI loads MRI 4.1's lib/open-uri.rb, unchanged (ruby/open-uri-mri.rb),
// on net/http: its options (headers, progress and redirect hooks, proxies,
// TLS settings), OpenURI::HTTPRedirect and Meta, as the pure build has it
func initOpenURI(mrb *oruby.MrbState) interface{} {
	if _, err := mrb.Resolve("time"); err != nil {
		return err
	}
	load(mrb, "open-uri-mri")
	return nil
}
