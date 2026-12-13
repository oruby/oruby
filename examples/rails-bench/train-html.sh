#!/bin/sh
set -eu
BENCH_ONLY='posts (html)' BENCH_N=1 BENCH_BODY="$2" exec "$1"
