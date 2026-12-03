# syntax=docker/dockerfile:1
ARG ORUBY_COMPILER_IMAGE=oruby-compiler:bench
ARG MRI_IMAGE=ruby:4.1.0-preview1-bookworm
ARG GO_BUILD_JOBS=2

FROM ${MRI_IMAGE} AS gems
ENV GEM_HOME=/opt/ibis-gems
ENV PATH=/opt/ibis-gems/bin:$PATH
RUN gem install --no-document \
    activesupport:8.1.4.1 activemodel:8.1.4.1 activerecord:8.1.4.1 \
    actionpack:8.1.4.1 actionview:8.1.4.1 erubi:1.13.1 \
    rack:3.2.8 rack-session:2.1.2 rack-test:2.3.0 rackup:2.3.1 \
    i18n:1.15.2 tzinfo:2.0.6 concurrent-ruby:1.3.8 \
    rails-html-sanitizer:1.7.2 rails-dom-testing:2.3.0 loofah:2.25.3 crass:1.0.8 \
    sqlite3:2.10.2 puma:8.1.2

FROM ${ORUBY_COMPILER_IMAGE} AS build
ARG GO_BUILD_JOBS
WORKDIR /src
COPY . .
RUN --mount=type=cache,target=/root/.cache/go-build \
    make libmruby.a && go build -o /out/orubyc ./cmd/orubyc
COPY --from=gems /opt/ibis-gems/gems /gems
WORKDIR /src/bench/pure_rails_api
RUN --mount=type=cache,target=/root/.cache/go-build \
    GEMS_DIR=/gems sh gen_aot.sh \
    && CGO_ENABLED=0 go build -p "$GO_BUILD_JOBS" -tags 'oruby_pure railsaot' -ldflags '-s -w' -o /out/rails-api .
RUN for route in 'GET /health' 'GET /posts' 'GET /posts/1' 'GET /posts_html' 'POST /posts'; do \
      BENCH_RECORD_TEMPLATES=aot_evals.jsonl RAILS_BENCH_MODE=projection-endpoint IBIS_JSON=1 \
        /out/rails-api -aot -workers 1 \
        -inproc -c 1 -dur 20ms -route "$route" -gems-dir /gems -orubyc /out/orubyc \
        -record-eval-cache /out/ibis.cache || exit 1; \
    done && test -s aot_evals.jsonl && mkdir -p /out/runtime-tmp
RUN --mount=type=cache,target=/root/.cache/go-build \
    GEMS_DIR=/gems sh gen_aot.sh \
    && CGO_ENABLED=0 go build -p "$GO_BUILD_JOBS" -tags 'oruby_pure railsaot' -ldflags '-s -w' -o /out/rails-api .
RUN BENCH_EXPECT_COMPILED_TEMPLATES=1 RAILS_BENCH_MODE=projection-endpoint IBIS_JSON=1 \
    /out/rails-api -aot -workers 1 -inproc -c 1 -dur 20ms -route 'GET /posts_html' \
      -gems-dir /gems -eval-cache /out/ibis.cache \
    && mkdir /out/gems \
    && while read -r gem; do cp -R "/gems/$gem" /out/gems/ || exit 1; done < gems.txt

FROM scratch AS ibis
WORKDIR /src/bench/pure_rails_api
COPY --from=build /out/rails-api /out/ibis.cache /out/
COPY --from=build /out/runtime-tmp /tmp
COPY --from=build /out/gems /gems
COPY bench/pure_rails_api/ruby /src/bench/pure_rails_api/ruby
ENV RAILS_BENCH_MODE=projection-endpoint IBIS_JSON=1 GOMAXPROCS=1
EXPOSE 8080
ENTRYPOINT ["/out/rails-api"]
CMD ["-aot", "-workers", "1", "-gems-dir", "/gems", "-eval-cache", "/out/ibis.cache", "-addr", ":8080"]

FROM gems AS mri
WORKDIR /app
COPY bench/pure_rails_api/Gemfile /app/Gemfile
RUN bundle lock --local
COPY bench/pure_rails_api/ruby /app
ENV RAILS_BENCH_MODE=projection-endpoint RUBY_YJIT_ENABLE=1 RAILS_BENCH_DB=/tmp/rails-bench.sqlite3
EXPOSE 8080
CMD ["bundle", "exec", "puma", "-b", "tcp://0.0.0.0:8080", "-t", "1:1", "config.ru"]
