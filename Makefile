ifeq ($(OS),Windows_NT)
	# MSYS2 UCRT64 shell (make, gcc, ruby from pacman; Go on PATH): the Unix
	# build, with .exe programs
	export MRUBY_CONFIG:=../scripts/build_config_unix.rb
	MAKE=make
	COPY=cp
	EXE=.exe
	# rake there is a .bat/Ruby polyglot make cannot run: Ruby runs it
	MRUBY_MAKE_ARGS=RAKE="ruby -S rake"
else
	UNAME_S := $(shell uname -s)
	ifeq ($(UNAME_S),Darwin)
		export MRUBY_CONFIG:=../scripts/build_config_darwin.rb
	else
		export MRUBY_CONFIG:=../scripts/build_config_unix.rb
	endif
	MAKE=make
	COPY=\cp
endif

all : libmruby.a bin
	ruby scripts/check_api.rb
	go build .

# bin/ next to lib/oruby is the install layout, so bin/oruby runs in-tree;
# gem, bundle, irb, ... beside it are RubyGems stubs (scripts/gen_bin_stubs.rb).
# scripts/gen_prism.rb writes Ruby::Prism and Ripper into lib/oruby/4.1.0
# (generated from mruby's vendored Prism, ignored by git).
# lib/liboruby-capi.a and lib/libmruby.a: what mkmf's link tests link with
# (RbConfig LIBRUBYARG), the Ruby C API (gem/capi) and libmruby as static
# libraries; extensions themselves are compiled into an oruby binary by
# `oruby build` (cmd/orubyc).
CAPI_CFLAGS = -Igem/capi/include -I. -Imruby/include -Imruby/build/host/include -DMRB_INT64 -DMRB_HIGH_PROFILE -DMRB_WORD_BOXING -DMRB_CONST_CACHE_SIZE=1024 -DMRB_IV_CACHE_SIZE=1024 -DMRB_SYMBOL_MAX=0 -DMRB_USE_DEBUG_HOOK -DHAVE_MRUBY_ENCODING_GEM -DMRB_UTF8_STRING -DMRB_USE_RATIONAL -DMRB_USE_SET -DMRB_USE_COERCE -DMRB_USE_BIGINT -DMRB_USE_COMPLEX -DMRB_USE_REFINEMENTS -DMRB_USE_GC_WEAK

capi-lib : libmruby.a
	cc -O2 -c $(CAPI_CFLAGS) -o mruby/build/host/oruby-capi.o gem/capi/capi.c
	ar rcs lib/liboruby-capi.a mruby/build/host/oruby-capi.o
	$(COPY) mruby/build/host/lib/libmruby.a lib/libmruby.a

# libmruby.a is linked in by cgo LDFLAGS, which Go's build cache does not
# hash: its digest as a -X flag (of no variable) makes a rebuilt libmruby
# relink the tools instead of reusing binaries built on the old one
LIBMRUBY_LINK = -ldflags=-X=main.libmrubyID=$(shell ruby -rdigest -e "print Digest::SHA256.file(%q(mruby/build/host/lib/libmruby.a)).hexdigest[0,16]")

bin : libmruby.a capi-lib
	ruby scripts/gen_prism.rb
	go run $(LIBMRUBY_LINK) ./tools/genbytecode -core-ext
	go run $(LIBMRUBY_LINK) ./tools/genbytecode -stdlib-dir lib/oruby/4.1.0 -out lib/oruby/4.1.0/rubygems.orb
	go run $(LIBMRUBY_LINK) ./tools/genbytecode -stdlib-extra -stdlib-dir lib/oruby/4.1.0 -out lib/oruby/4.1.0/stdlib.orb
	go build $(LIBMRUBY_LINK) -o bin/oruby$(EXE) ./cmd/oruby
	go build $(LIBMRUBY_LINK) -o bin/orbi$(EXE) ./cmd/orbi
	go build $(LIBMRUBY_LINK) -o bin/orubyc$(EXE) ./cmd/orubyc
	CGO_ENABLED=0 go build -tags oruby_pure -o bin/oruby-pure$(EXE) ./cmd/oruby-pure
	go build $(LIBMRUBY_LINK) -o bin/oruby-evalc$(EXE) ./cmd/oruby-evalc
	bin/oruby$(EXE) scripts/gen_bin_stubs.rb bin
	bin/oruby$(EXE) scripts/make_site_dirs.rb

PREFIX ?= /usr/local

install : bin
	install -d $(PREFIX)/bin $(PREFIX)/lib
	install bin/oruby$(EXE) bin/orbi$(EXE) bin/orubyc$(EXE) bin/oruby-pure$(EXE) bin/oruby-evalc$(EXE) $(PREFIX)/bin
	cp -R lib/oruby $(PREFIX)/lib/
	go run $(LIBMRUBY_LINK) ./tools/genbytecode -stdlib-dir $(PREFIX)/lib/oruby/4.1.0 -out $(PREFIX)/lib/oruby/4.1.0/rubygems.orb
	go run $(LIBMRUBY_LINK) ./tools/genbytecode -stdlib-extra -stdlib-dir $(PREFIX)/lib/oruby/4.1.0 -out $(PREFIX)/lib/oruby/4.1.0/stdlib.orb
	$(PREFIX)/bin/oruby$(EXE) scripts/gen_bin_stubs.rb $(PREFIX)/bin
	$(PREFIX)/bin/oruby$(EXE) scripts/make_site_dirs.rb
	install -m 644 lib/liboruby-capi.a lib/libmruby.a $(PREFIX)/lib
	install -d $(PREFIX)/include/oruby-4.1.0
	cp -R gem/capi/include/ $(PREFIX)/include/oruby-4.1.0/

test:
	go test
	go test ./ibis/...
	(cd cmd/orubyc && go test)
	(cd compiler && go test)
	(cd gem/assert && go test)
	(cd gem/base64 && go test)
	(cd gem/bigdecimal && go test)
	(cd gem/bigint && go test)
	(cd gem/capi/testext && go test)
	(cd gem/core_ext && go test)
	(cd gem/coverage && go test)
	(cd gem/database && go test)
	(cd gem/date && go test)
	(cd gem/digest && go test)
	(cd gem/env && go test)
	(cd gem/erubi && go test)
	(cd gem/etc && go test)
	(cd gem/ffi && go test)
	(cd gem/fiddle && go test)
	(cd gem/fullcore && go test)
	(cd gem/stdlib && go test)
	(cd gem/http && go test)
	(cd gem/io && go test)
	(cd gem/io/console && go test)
	(cd gem/io/file && go test)
	(cd gem/io/popen && go test)
	(cd gem/isolated_worker && go test)
	(cd gem/json && go test)
	(cd gem/load && go test)
	(cd gem/marshal && go test)
	(cd gem/nethttp && go test)
	(cd gem/objspace && go test)
	(cd gem/oj && go test)
	(cd gem/process && go test)
	(cd gem/pty && go test)
	(cd gem/racc && go test)
	(cd gem/ractor && go test)
	(cd gem/rack && go test)
	(cd gem/rbs && go test)
	(cd gem/regexp && go test)
	(cd gem/regexp/full && go test)
#	(cd gem/signal && go test)
	(cd gem/socket && go test)
	(cd gem/strscan && go test)
	(cd gem/thread && go test)
	(cd gem/time && go test)
	(cd gem/uri && go test)
	(cd gem/yaml && go test)
	(cd gem/transcode && go test)
	(cd gem/zlib && go test)
	(cd gem/zlibgo && go test)
	(cd goext && go test ./...)

# tools/gensym: the names oruby looks up become presyms (the mruby-oruby-presym
# gem), then Go constants for them (presym_gen.go) from the built table
libmruby.a :
	go run ./tools/gensym -c
	(cd mruby && $(MAKE) $(MRUBY_MAKE_ARGS))
	go run ./tools/gensym -go

pull :
	git submodule init
	git submodule update --remote
	(cd mruby && git submodule update --init)
	ruby scripts/mruby_patch_check.rb

# every build-time patch tried on upstream mruby's master, without moving the
# submodule: all the drifted spots at once, where the build stops at the first
patch-check :
	git -C mruby fetch -q origin
	git -C mruby worktree add -f --detach ../tmp/mruby-next origin/master
	ruby scripts/mruby_patch_check.rb tmp/mruby-next; s=$$?; git -C mruby worktree remove --force ../tmp/mruby-next; exit $$s

check :
	ruby scripts/check_api.rb

update : clean pull libmruby.a

clean :
	(cd mruby && $(MAKE) clean)
	go clean .
	go clean --cache
