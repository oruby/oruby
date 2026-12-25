package orubyfastblank_test

import (
	"testing"

	"github.com/oruby/oruby/goext/internal/gemtest"
	_ "github.com/oruby/oruby/goext/oruby-fast_blank"
)

func TestFastBlank(t *testing.T) {
	gemtest.Run(t, `
require "fast_blank"

raise "empty" unless "".blank?
raise "spaces" unless "   \t\r\n\f\v ".blank?
raise "nbsp" unless "\u00a0\u3000".blank?
raise "nonblank" if " a ".blank?
raise "blank_as" unless "  ".blank_as? && !"x".blank_as?
`)
}
