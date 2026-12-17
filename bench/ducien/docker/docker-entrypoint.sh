#!/bin/sh
# Entry of the image. Without arguments: prepare the databases (create them,
# load the schema and seeds, or run pending migrations), then serve. With
# arguments: run that command instead (`docker run IMAGE db:migrate`,
# `docker run IMAGE runner 'p User.count'`, ...).
set -e
if [ $# -eq 0 ]; then
  /usr/local/bin/ducien db:prepare
  exec /usr/local/bin/ducien
fi
exec /usr/local/bin/ducien "$@"
