//go:build cgo && !oruby_pure

/* re_compile.c as scripts/mruby_vm_compat.rb patches it (regexp_compiler) */
#include "../../../mruby/build/host/oruby-core/regexp/re_compile.c"
