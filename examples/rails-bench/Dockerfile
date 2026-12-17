# syntax=docker/dockerfile:1
# Same application under MRI, ORuby bytecode (orb) and ORuby native (AOT), built
# from the repository root:  docker build -f examples/rails-bench/Dockerfile --target <mri|orb|native> .
ARG ORUBY_COMPILER_IMAGE=compiler

FROM ruby:4.1.0-preview1-bookworm AS ruby

FROM golang:1.27-bookworm AS toolchain
RUN apt-get update && apt-get install -y --no-install-recommends \
    clang libreadline-dev libncurses-dev libffi-dev libyaml-dev libssl-dev \
    libxml2-dev libxslt1-dev libsqlite3-dev zlib1g-dev \
    && rm -rf /var/lib/apt/lists/*
COPY --from=ruby /usr/local/bin/ /usr/local/bin/
COPY --from=ruby /usr/local/lib/ /usr/local/lib/
COPY --from=ruby /usr/local/include/ /usr/local/include/
RUN ldconfig

FROM toolchain AS compiler
WORKDIR /src
COPY --exclude=examples . .
RUN --mount=type=cache,target=/root/.cache/go-build make bin
ENV PATH=/src/bin:$PATH ORUBY_SRC=/src

FROM toolchain AS gems
WORKDIR /app
COPY examples/rails-bench/Gemfile examples/rails-bench/Gemfile.lock ./
ENV GEM_HOME=/opt/gems BUNDLE_FORCE_RUBY_PLATFORM=true \
    BUNDLE_BUILD__NOKOGIRI=--use-system-libraries \
    BUNDLE_BUILD__SQLITE3=--enable-system-libraries
RUN bundle install

FROM ${ORUBY_COMPILER_IMAGE} AS project-gems
ENV ORUBY_SRC=/src GEM_HOME=/opt/gems
WORKDIR /app
COPY --from=gems /opt/gems /opt/gems
COPY examples/rails-bench/Gemfile examples/rails-bench/Gemfile.lock examples/rails-bench/oruby.yml ./

FROM project-gems AS orb-runtime-build
RUN --mount=type=cache,target=/root/.cache/go-build \
    /src/bin/oruby build --target=dev --no-gems --go-ext=nokogiri --output=/out/bin/oruby \
    && strip --strip-unneeded /out/bin/oruby

FROM project-gems AS sqlite-shared
WORKDIR /extension
RUN /src/bin/oruby /opt/gems/gems/sqlite3-2.10.2/ext/sqlite3/extconf.rb --enable-system-libraries \
    && make \
    && install -D -m 755 sqlite3_native.so /out/sqlite3/sqlite3_native.so \
    && strip --strip-unneeded /out/sqlite3/sqlite3_native.so

FROM project-gems AS app-build
COPY examples/rails-bench/bench.rb examples/rails-bench/config.ru ./
COPY examples/rails-bench/app/ app/
COPY examples/rails-bench/config/ config/

FROM app-build AS orb-build
RUN /src/bin/oruby build --target=orb

FROM app-build AS native-build
ARG NATIVE_BUILD_JOBS=1
ARG NATIVE_AOT_SCOPE=app
ARG NATIVE_LDFLAGS="-s -w"
RUN --mount=type=cache,target=/root/.cache/go-build \
    CONFIGURE_ARGS=--enable-system-libraries /src/bin/oruby build --target=native --aot-scope="$NATIVE_AOT_SCOPE" --go-ext=nokogiri \
    && cd build/rails-bench_go \
    && CGO_CFLAGS_ALLOW=.* CGO_LDFLAGS_ALLOW=.* go build -mod=mod -p "$NATIVE_BUILD_JOBS" -ldflags="$NATIVE_LDFLAGS" -o /out/bin/rails-bench ./main

# MRI reference: the same Gemfile and sources, run by the same Ruby as the gems were built with
FROM gems AS mri
WORKDIR /app
ENV BUNDLE_GEMFILE=/app/Gemfile RAILS_ENV=production BENCH_TMP=/tmp
COPY examples/rails-bench/bench.rb examples/rails-bench/config.ru ./
COPY examples/rails-bench/app/ app/
COPY examples/rails-bench/config/ config/
CMD ["bundle", "exec", "ruby", "bench.rb"]

FROM debian:bookworm-slim AS runtime-libs
RUN apt-get update && apt-get install -y --no-install-recommends libffi8 libsqlite3-0 \
    && rm -rf /var/lib/apt/lists/* \
    && install -d /out/usr/lib \
    && install -m 644 /usr/lib/*-linux-gnu/libffi.so.8 /out/usr/lib/libffi.so.8 \
    && install -m 644 /usr/lib/*-linux-gnu/libsqlite3.so.0 /out/usr/lib/libsqlite3.so.0 \
    && install -d -o 65532 -g 65532 /data

FROM gcr.io/distroless/base-nossl-debian13:nonroot AS runtime
COPY --from=runtime-libs /out/ /
COPY --from=runtime-libs --chown=65532:65532 /data/ /data/
WORKDIR /app
ENV RAILS_ENV=production BENCH_TMP=/data
COPY --from=project-gems /src/lib/oruby/4.1.0/ /src/lib/oruby/4.1.0/

FROM runtime AS orb
ENV RUBYLIB=/app/native
COPY --from=sqlite-shared /out/ /app/native/
COPY --from=orb-runtime-build /out/bin/oruby /src/bin/oruby
COPY --from=orb-build /app/build/rails-bench.orb /app/rails-bench.orb
USER 65532:65532
CMD ["/src/bin/oruby", "/app/rails-bench.orb"]

FROM runtime AS native
COPY --from=native-build /out/bin/rails-bench /src/bin/rails-bench
USER 65532:65532
CMD ["/src/bin/rails-bench"]

# Train on a disposable seeded database, compile the captured Rails template
# methods, then verify the native render against the training response.
FROM app-build AS ibis-html-build
COPY --chmod=755 examples/rails-bench/train-html.sh /train-html.sh
ENV GOMAXPROCS=2 GOFLAGS=-p=2 ORUBY_EVAL_COMPILER=/src/bin/orubyc
RUN --mount=type=cache,target=/root/.cache/go-build sh /src/scripts/ibis/build-rails-html.sh /out /train-html.sh --go-ext=sqlite3,nokogiri,erb \
    && BENCH_HTML_VERIFY=/tmp/control /out/ibis-control \
    && BENCH_HTML_VERIFY=/tmp/optimized /out/ibis \
    && diff -r /tmp/control /tmp/optimized
RUN --mount=type=cache,target=/root/.cache/go-build cd /src && go build -ldflags '-s -w -linkmode external -extldflags "-static"' -o /out/oruby-evalc ./cmd/oruby-evalc

FROM debian:bookworm-slim AS ibis-html-runtime
WORKDIR /app
ENV ORUBY_EVAL_COMPILER=/usr/local/bin/oruby-evalc RAILS_ENV=production BENCH_TMP=/tmp
# Rails discovers app models and views through its filesystem resolver.
COPY --from=app-build /app/app/ app/
COPY --from=app-build /app/config/ config/
COPY --from=app-build /app/Gemfile /app/Gemfile.lock ./
COPY --from=ibis-html-build /out/oruby-evalc /usr/local/bin/
USER 65532:65532

FROM ibis-html-runtime AS ibis-html-erb
COPY --from=ibis-html-build /out/ibis /usr/local/bin/ibis
ENTRYPOINT ["/usr/local/bin/ibis"]

FROM ibis-html-runtime AS ibis-html-control
COPY --from=ibis-html-build /out/ibis-control /usr/local/bin/ibis
ENTRYPOINT ["/usr/local/bin/ibis"]

# Opt in only read-only views whose counts may share one database snapshot.
FROM app-build AS ibis-count-build
COPY --chmod=755 examples/rails-bench/train-html.sh /train-html.sh
RUN python3 /src/scripts/ibis/prepare-association-counts.py app/views/posts/index.html.erb
ENV GOMAXPROCS=2 GOFLAGS=-p=2 ORUBY_EVAL_COMPILER=/src/bin/orubyc
RUN --mount=type=cache,target=/root/.cache/go-build sh /src/scripts/ibis/build-rails-html.sh /out /train-html.sh --go-ext=sqlite3,nokogiri,erb
COPY --from=ibis-html-build /tmp/control /tmp/reference
RUN BENCH_COUNT_SQL=batch BENCH_HTML_VERIFY=/tmp/batch /out/ibis && diff -r /tmp/reference /tmp/batch
FROM ibis-html-runtime AS ibis-html-counts
COPY --from=ibis-count-build /app/app/ app/
COPY --from=ibis-count-build /app/config/ config/
COPY --from=ibis-count-build /out/ibis /usr/local/bin/ibis
ENTRYPOINT ["/usr/local/bin/ibis"]

# Guarded use of the grouped query's live Rails cache entries.
FROM app-build AS ibis-lookup-build
COPY scripts/ibis/prepare-association-counts.py scripts/ibis/association-counts.rb scripts/ibis/association-count-lookup.rb /count-pass/
COPY --chmod=755 examples/rails-bench/train-html.sh /train-html.sh
RUN python3 /count-pass/prepare-association-counts.py --lookup app/views/posts/index.html.erb
ENV GOMAXPROCS=2 GOFLAGS=-p=2 ORUBY_EVAL_COMPILER=/src/bin/orubyc
RUN --mount=type=cache,target=/root/.cache/go-build sh /src/scripts/ibis/build-rails-html.sh /out /train-html.sh --go-ext=sqlite3,nokogiri,erb
COPY --from=ibis-count-build /tmp/batch /tmp/reference
RUN BENCH_COUNT_SQL=batch BENCH_HTML_VERIFY=/tmp/lookup /out/ibis && diff -r /tmp/reference /tmp/lookup
FROM ibis-html-runtime AS ibis-html-count-lookup
COPY --from=ibis-lookup-build /app/app/ app/
COPY --from=ibis-lookup-build /app/config/ config/
COPY --from=ibis-lookup-build /out/ibis /usr/local/bin/ibis
ENTRYPOINT ["/usr/local/bin/ibis"]

FROM app-build AS ibis-size-build
COPY scripts/ibis/prepare-association-counts.py scripts/ibis/association-counts.rb scripts/ibis/association-count-lookup.rb scripts/ibis/association-size-lookup.rb /count-pass/
COPY --chmod=755 examples/rails-bench/train-html.sh /train-html.sh
RUN python3 /count-pass/prepare-association-counts.py --size-lookup app/views/posts/index.html.erb
ENV GOMAXPROCS=2 GOFLAGS=-p=2 ORUBY_EVAL_COMPILER=/src/bin/orubyc
RUN --mount=type=cache,target=/root/.cache/go-build sh /src/scripts/ibis/build-rails-html.sh /out /train-html.sh --go-ext=sqlite3,nokogiri,erb
COPY --from=ibis-count-build /tmp/batch /tmp/reference
RUN BENCH_COUNT_SQL=batch BENCH_HTML_VERIFY=/tmp/lookup /out/ibis && diff -r /tmp/reference /tmp/lookup
FROM ibis-html-runtime AS ibis-html-size-lookup
COPY --from=ibis-size-build /app/app/ app/
COPY --from=ibis-size-build /app/config/ config/
COPY --from=ibis-size-build /out/ibis /usr/local/bin/ibis
ENTRYPOINT ["/usr/local/bin/ibis"]

# The fixture enables guarded size lookups only for the posts index.
FROM ibis-html-size-lookup AS ibis-html

# Compile the original Action View tag helper alongside the app and its ERB.
FROM app-build AS ibis-tag-build
COPY --chmod=755 examples/rails-bench/train-html.sh /train-html.sh
RUN python3 /src/scripts/ibis/prepare-association-counts.py app/views/posts/index.html.erb \
    && printf '\ncompiler:\n  aot_scope: app\n  aot_gem_files:\n    - gems/actionview-8.1.4.1/lib/action_view/helpers/tag_helper.rb\n' >> oruby.yml
ENV GOMAXPROCS=2 GOFLAGS=-p=2 ORUBY_EVAL_COMPILER=/src/bin/orubyc
RUN --mount=type=cache,target=/root/.cache/go-build sh /src/scripts/ibis/build-rails-html.sh /out /train-html.sh --go-ext=sqlite3,nokogiri,erb
COPY --from=ibis-count-build /tmp/batch /tmp/reference
RUN BENCH_COUNT_SQL=batch BENCH_HTML_VERIFY=/tmp/tags /out/ibis && diff -r /tmp/reference /tmp/tags
FROM ibis-html-runtime AS ibis-html-tags
COPY --from=ibis-tag-build /app/app/ app/
COPY --from=ibis-tag-build /app/config/ config/
COPY --from=ibis-tag-build /out/ibis /usr/local/bin/ibis
ENTRYPOINT ["/usr/local/bin/ibis"]

# Build an independent grouped-count image with row-local path reuse.
FROM app-build AS ibis-path-build
COPY scripts/ibis/prepare-row-paths.py scripts/ibis/row-paths.rb /path-pass/
COPY --chmod=755 examples/rails-bench/train-html.sh /train-html.sh
RUN python3 /src/scripts/ibis/prepare-association-counts.py app/views/posts/index.html.erb \
    && python3 /path-pass/prepare-row-paths.py app/views/posts/index.html.erb /opt/gems/gems/actionpack-8.1.4.1
ENV GOMAXPROCS=2 GOFLAGS=-p=2 ORUBY_EVAL_COMPILER=/src/bin/orubyc
RUN --mount=type=cache,target=/root/.cache/go-build sh /src/scripts/ibis/build-rails-html.sh /out /train-html.sh --go-ext=sqlite3,nokogiri,erb
COPY --from=ibis-count-build /tmp/batch /tmp/reference
RUN BENCH_COUNT_SQL=batch BENCH_HTML_VERIFY=/tmp/paths /out/ibis && diff -r /tmp/reference /tmp/paths
FROM ibis-html-runtime AS ibis-html-paths
COPY --from=ibis-path-build /app/app/ app/
COPY --from=ibis-path-build /app/config/ config/
COPY --from=ibis-path-build /out/ibis /usr/local/bin/ibis
ENTRYPOINT ["/usr/local/bin/ibis"]

# ORuby bytecode with an unstripped binary and perf, for C-level profiles:
#   docker run --rm --privileged -e BENCH_ONLY="posts (html)" -e BENCH_N=1500 rails-bench:orb-perf /perf.sh
FROM project-gems AS orb-perf-build
RUN --mount=type=cache,target=/root/.cache/go-build \
    /src/bin/oruby build --target=dev --no-gems --go-ext=nokogiri --output=/out/bin/oruby

FROM project-gems AS orb-perf
RUN apt-get update && apt-get install -y --no-install-recommends linux-perf && rm -rf /var/lib/apt/lists/* \
    && (command -v perf || ln -s "$(ls /usr/bin/perf_* | head -1)" /usr/bin/perf)
COPY --from=sqlite-shared /out/ /app/native/
COPY --from=orb-perf-build /out/bin/oruby /src/bin/oruby-perf
COPY --from=orb-build /app/build/rails-bench.orb /app/rails-bench.orb
ENV RUBYLIB=/app/native RAILS_ENV=production BENCH_TMP=/tmp
# BOOT_DELAY ms skips boot and seeding; sampling covers the timed requests
RUN printf '#!/bin/sh\nperf record -F 1999 -D ${BOOT_DELAY:-6000} -o /tmp/perf.data -- /src/bin/oruby-perf /app/rails-bench.orb\nperf report -i /tmp/perf.data --stdio --no-children --sort sym 2>/dev/null | grep -v "^#" | grep -v "^$" | head -${TOP:-70}\n' > /perf.sh && chmod +x /perf.sh

# Native build with perf; build with --build-arg NATIVE_LDFLAGS= (unstripped):
#   docker run --rm --privileged -e BENCH_ONLY="posts (html)" -e BENCH_N=1500 rails-bench:native-perf /perf.sh
FROM runtime-libs AS native-perf-libs
FROM project-gems AS native-perf
RUN apt-get update && apt-get install -y --no-install-recommends linux-perf libffi8 libsqlite3-0 && rm -rf /var/lib/apt/lists/* \
    && (command -v perf || ln -s "$(ls /usr/bin/perf_* | head -1)" /usr/bin/perf)
COPY --from=native-build /out/bin/rails-bench /src/bin/rails-bench
ENV RAILS_ENV=production BENCH_TMP=/tmp
RUN printf '#!/bin/sh\nperf record -F 1999 -D ${BOOT_DELAY:-6000} -o /tmp/perf.data -- /src/bin/rails-bench\nperf report -i /tmp/perf.data --stdio --no-children --sort sym 2>/dev/null | grep -v "^#" | grep -v "^$" | head -${TOP:-70}\n' > /perf.sh && chmod +x /perf.sh
