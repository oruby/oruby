//go:build oruby_pure

package nokogiri

import (
	_ "embed"

	rt "github.com/oruby/oruby/rt"
)

//go:generate ../../bin/orubyc -o nokogiri.mrb nokogiri.rb

//go:embed nokogiri.mrb
var nokogiriMrb []byte

func loadNokogiriRuby(mrb *rt.MrbState) {
	if _, err := mrb.LoadIrepBytes(nokogiriMrb); err != nil {
		panic(err)
	}
}
