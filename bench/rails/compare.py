#!/usr/bin/env python3
"""Compare a Rails fixture on MRI+YJIT and successive ORuby builds."""

import argparse
from concurrent.futures import ProcessPoolExecutor
import hashlib
import http.client
import math
import multiprocessing
import os
import re
import statistics
import time


CSRF = re.compile(rb'(<meta name="csrf-token" content="|name="authenticity_token" value=")[^"]+')
START = None


def initialize_worker(barrier):
    global START
    START = barrier


def request(connection, path, headers):
    connection.request("GET", path, headers=headers)
    response = connection.getresponse()
    return response.status, response.getheader("Content-Type"), response.read(), response.getheader("X-Ibis-Native")


def response_for_comparison(response, mask_csrf):
    status, content_type, body, _ = response
    if mask_csrf:
        body = CSRF.sub(rb"\g<1>TOKEN", body)
    return status, content_type, body


def measure_connection(port, path, headers, reference, args):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
    timings = []
    expect_native = ((args.require_native and port == args.after) or
                     (args.require_before_native and port == args.before))
    try:
        for _ in range(args.warmup):
            response = request(connection, path, headers)
            if expect_native and response[3] != "1":
                raise RuntimeError(f"{port} {path}: warmup fell back to Rails")
            if response_for_comparison(response, args.mask_csrf) != reference:
                raise RuntimeError(f"{port} {path}: warmup response differs from MRI")
        if START is not None:
            START.wait(timeout=30)
        batch_start = time.perf_counter_ns()
        for _ in range(args.samples):
            start = time.perf_counter_ns()
            response = request(connection, path, headers)
            elapsed = (time.perf_counter_ns() - start) / 1_000
            if expect_native and response[3] != "1":
                raise RuntimeError(f"{port} {path}: measured request fell back to Rails")
            if response_for_comparison(response, args.mask_csrf) != reference:
                raise RuntimeError(f"{port} {path}: response differs from MRI")
            timings.append(elapsed)
        batch_end = time.perf_counter_ns()
    except (OSError, http.client.HTTPException) as error:
        raise RuntimeError(f"{port} {path}: {error}") from error
    finally:
        connection.close()
    return timings, batch_start, batch_end


def measure(port, path, headers, reference, args, executor):
    if executor is None:
        batches = [measure_connection(port, path, headers, reference, args)]
    else:
        targets = [port, *args.mri_worker_port] if port == args.mri else [port]
        results = [executor.submit(measure_connection, targets[i % len(targets)], path, headers, reference, args)
                   for i in range(args.concurrency)]
        batches = [result.result() for result in results]
    timings = [elapsed for batch, _, _ in batches for elapsed in batch]
    if args.concurrency == 1:
        duration_us = sum(timings)
    else:
        duration_us = (max(end for _, _, end in batches) - min(start for _, start, _ in batches)) / 1_000
    return (
        statistics.median(timings),
        sorted(timings)[math.ceil(len(timings) * 0.95) - 1],
        len(timings) * 1e6 / duration_us,
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--mri", type=int, required=True, help="MRI+YJIT port")
    parser.add_argument("--mri-worker-port", type=int, action="append", default=[], help="additional independent MRI worker ports")
    parser.add_argument("--before", type=int, help="unoptimized ORuby port")
    parser.add_argument("--after", type=int, help="optimized ORuby port")
    parser.add_argument("--path", action="append", required=True)
    parser.add_argument("--host")
    parser.add_argument("--mask-csrf", action="store_true")
    parser.add_argument("--require-before-native", action="store_true", help="require native delivery on every --before response")
    parser.add_argument("--require-native", action="store_true", help="require X-Ibis-Native: 1 on every --after response")
    parser.add_argument("--warmup", type=int, default=50)
    parser.add_argument("--samples", type=int, default=200, help="measured requests per connection per round")
    parser.add_argument("--concurrency", type=int, default=1, help="concurrent HTTP connections")
    parser.add_argument("--rounds", type=int, default=5)
    args = parser.parse_args()
    if args.before is None and args.after is None:
        parser.error("provide at least one ORuby port")
    if args.require_native and args.after is None:
        parser.error("--require-native requires --after")
    if args.require_before_native and args.before is None:
        parser.error("--require-before-native requires --before")
    if min(args.warmup, args.samples, args.rounds, args.concurrency) < 1:
        parser.error("warmup, samples, rounds and concurrency must be positive")

    ports = [args.mri, args.before, args.after]
    active = [port for port in ports if port is not None]
    if len(set(active + args.mri_worker_port)) != len(active) + len(args.mri_worker_port):
        parser.error("each compared runtime must use a distinct port")
    if args.mri_worker_port and len(args.mri_worker_port) + 1 != args.concurrency:
        parser.error("independent MRI worker count must equal concurrency")
    headers = {"Accept": "text/html"}
    if args.host:
        headers["Host"] = args.host
    if cookie := os.environ.get("IBIS_BENCH_COOKIE"):
        headers["Cookie"] = cookie
    rows = []
    for path in args.path:
        connection = http.client.HTTPConnection("127.0.0.1", args.mri, timeout=10)
        try:
            reference = response_for_comparison(request(connection, path, headers), args.mask_csrf)
        finally:
            connection.close()
        if reference[0] != 200:
            raise RuntimeError(f"MRI {path}: status {reference[0]}")
        print(f"{path}: {len(reference[2])} bytes, SHA-256 {hashlib.sha256(reference[2]).hexdigest()}")

        rounds = {port: [] for port in active}
        executor = None
        if args.concurrency > 1:
            # Independent client processes avoid the Python GIL serializing
            # concurrent requests and response comparisons.
            context = multiprocessing.get_context("spawn")
            executor = ProcessPoolExecutor(max_workers=args.concurrency, mp_context=context,
                                           initializer=initialize_worker,
                                           initargs=(context.Barrier(args.concurrency),))
        try:
            for index in range(args.rounds):
                ordered = active if index % 2 == 0 else active[::-1]
                for port in ordered:
                    rounds[port].append(measure(port, path, headers, reference, args, executor))
        finally:
            if executor is not None:
                executor.shutdown()
        medians = {port: [statistics.median(values) for values in zip(*results)] for port, results in rounds.items()}
        for metric, unit, index in (("p50", "us", 0), ("p95", "us", 1), ("throughput", "req/s", 2)):
            cells = [f"{medians[port][index]:,.1f}" if port is not None else "—" for port in ports]
            rows.append(f"| {path} {metric} ({unit}) | {' | '.join(cells)} |")

    print("\n| Metric | MRI 4.0.10 | ORuby Before | ORuby After |")
    print("|---|---:|---:|---:|")
    for row in rows:
        print(row)
    print("\nAll measured responses matched the MRI reference, after requested token masking.")
    if args.require_native:
        print("Every measured ORuby After response used a native route.")
    if args.require_before_native:
        print("Every measured ORuby Before response used a native route.")


if __name__ == "__main__":
    main()
