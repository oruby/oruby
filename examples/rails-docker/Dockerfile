# syntax=docker/dockerfile:1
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
COPY examples/rails-docker/Gemfile examples/rails-docker/Gemfile.lock ./
ENV GEM_HOME=/opt/gems BUNDLE_FORCE_RUBY_PLATFORM=true \
    BUNDLE_BUILD__NOKOGIRI=--use-system-libraries \
    BUNDLE_BUILD__SQLITE3=--enable-system-libraries
RUN bundle install

FROM ${ORUBY_COMPILER_IMAGE} AS project-gems
ENV ORUBY_SRC=/src GEM_HOME=/opt/gems
WORKDIR /app
COPY --from=gems /opt/gems /opt/gems
COPY examples/rails-docker/Gemfile examples/rails-docker/Gemfile.lock examples/rails-docker/oruby.yml ./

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
COPY examples/rails-docker/config.ru examples/rails-docker/run.rb examples/rails-docker/bench_rack.rb ./
COPY examples/rails-docker/app/ app/
COPY examples/rails-docker/config/ config/
COPY examples/rails-docker/lib/ lib/

FROM app-build AS orb-build
RUN /src/bin/oruby build --target=orb

FROM app-build AS native-build
ARG NATIVE_BUILD_JOBS=1
ARG NATIVE_AOT_SCOPE=app
RUN --mount=type=cache,target=/root/.cache/go-build \
    CONFIGURE_ARGS=--enable-system-libraries /src/bin/oruby build --target=native --aot-scope="$NATIVE_AOT_SCOPE" --go-ext=nokogiri \
    && cd build/rails-smoke_go \
    && CGO_CFLAGS_ALLOW=.* CGO_LDFLAGS_ALLOW=.* go build -mod=mod -p "$NATIVE_BUILD_JOBS" -ldflags="-s -w" -o /out/bin/rails-smoke ./main

FROM scratch AS orb-artifacts
COPY --from=orb-build /app/build/rails-smoke.orb /rails-smoke.orb
COPY --from=native-build /app/build/rails-smoke.orb /native-input.orb

# Reference image for measuring the same application under MRI and Puma.
FROM gems AS mri-gems
COPY examples/rails-docker/Gemfile.mri examples/rails-docker/Gemfile.mri.lock ./
RUN BUNDLE_GEMFILE=Gemfile.mri bundle install

FROM ruby AS mri
RUN apt-get update && apt-get install -y --no-install-recommends libsqlite3-0 libxslt1.1 \
    && rm -rf /var/lib/apt/lists/* \
    && install -d -o 65532 -g 65532 /data
WORKDIR /app
ENV GEM_HOME=/opt/gems BUNDLE_GEMFILE=/app/Gemfile.mri BUNDLE_FORCE_RUBY_PLATFORM=true \
    RAILS_ENV=production BLOG_DATABASE=/data/blog.sqlite3
COPY --from=mri-gems /opt/gems /opt/gems
COPY examples/rails-docker/Gemfile examples/rails-docker/Gemfile.mri examples/rails-docker/Gemfile.mri.lock examples/rails-docker/run.rb examples/rails-docker/config.ru examples/rails-docker/bench_rack.rb ./
COPY examples/rails-docker/app/ app/
COPY examples/rails-docker/config/ config/
COPY examples/rails-docker/lib/ lib/
USER 65532:65532
EXPOSE 3000
CMD ["bundle", "exec", "puma", "-b", "tcp://0.0.0.0:3000", "-t", "1:1", "config.ru"]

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
ENV RAILS_ENV=production BLOG_DATABASE=/data/blog.sqlite3
EXPOSE 3000
COPY --from=project-gems /src/lib/oruby/4.1.0/ /src/lib/oruby/4.1.0/

FROM runtime AS orb
ENV RUBYLIB=/app/native
COPY --from=sqlite-shared /out/ /app/native/
COPY --from=orb-runtime-build /out/bin/oruby /src/bin/oruby
COPY --from=orb-build /app/build/rails-smoke.orb /app/rails-smoke.orb
USER 65532:65532
CMD ["/src/bin/oruby", "/app/rails-smoke.orb"]

FROM runtime AS rails-smoke
COPY --from=native-build /out/bin/rails-smoke /src/bin/rails-smoke
USER 65532:65532
CMD ["/src/bin/rails-smoke"]

FROM rails-smoke AS native
