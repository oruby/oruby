# Runtime image: the static pure Ducien binary, oruby-evalc for string eval, and the
# app files it reads from disk (public/). Built by build.sh. It prepares the
# databases and serves; with arguments it runs a command (docker-entrypoint.sh).
FROM alpine:3.22
RUN apk add --no-cache tzdata ca-certificates && adduser -S -u 1000 rails
COPY --chown=1000 app/ /rails/
COPY ducien oruby-evalc docker-entrypoint.sh /usr/local/bin/
RUN mkdir -p /rails/tmp /rails/log /rails/storage && chown -R 1000 /rails/tmp /rails/log /rails/storage
WORKDIR /rails
USER 1000
ENV RAILS_ENV=production RAILS_WITHOUT_SSL=1 RAILS_LOG_LEVEL=warn RAILS_LOG_TO_STDOUT=1 \
    RAILS_SERVE_STATIC_FILES=1 RAILS_MAX_THREADS=1 \
    AWS_EC2_METADATA_DISABLED=true AWS_REGION=us-east-1 B2_REGION=us-east-1 B2_ENDPOINT=127.0.0.1:9 \
    B2_ACCESS_KEY_ID=local B2_SECRET_ACCESS_KEY=local B2_BUCKET=local \
    ORUBY_EVAL_COMPILER=/usr/local/bin/oruby-evalc GOGC=50 HOST=0.0.0.0 PORT=3000 \
    EXTRA_HOSTS=localhost,127.0.0.1 ASSUME_SSL=0 DB_HOST=host.docker.internal
EXPOSE 3000
ENTRYPOINT ["/usr/local/bin/docker-entrypoint.sh"]
