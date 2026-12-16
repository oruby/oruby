import argparse
import hashlib
import http.client
import math
import re
import statistics
import time

parser = argparse.ArgumentParser()
parser.add_argument("ports", type=int, nargs="+")
parser.add_argument("--path", default="/up")
parser.add_argument("--host")
parser.add_argument("--samples", type=int, default=2000)
parser.add_argument("--warmup", type=int, default=200)
parser.add_argument("--mask-csrf", action="store_true")
parser.add_argument("--cookie")
parser.add_argument("--accept")
args = parser.parse_args()
if args.samples < 1 or args.warmup < 1:
    parser.error("samples and warmup must be positive")

ports = args.ports
headers = {}
if args.host:
    headers["Host"] = args.host
if args.cookie:
    headers["Cookie"] = args.cookie
if args.accept:
    headers["Accept"] = args.accept
csrf = re.compile(rb'(<meta name="csrf-token" content="|name="authenticity_token" value=")[^"]+')
counts, timings = {}, {}
for port in ports:
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
    for i in range(args.warmup):
        conn.request("GET", args.path, headers=headers)
        response = conn.getresponse()
        data = response.read()
        if response.status != 200:
            raise RuntimeError(f"{port} {args.path}: {response.status}, {data[:1000]!r}")
    if args.mask_csrf:
        data = csrf.sub(rb"\g<1>TOKEN", data)
    counts[port] = (len(data), hashlib.sha256(data).hexdigest()[:16])
    timings[port] = []
    conn.close()
if len(set(counts.values())) > 1:
    raise RuntimeError(f"body mismatch: {counts}")
for round_index in range(3):
    for port in (ports if round_index % 2 == 0 else ports[::-1]):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
        samples = []
        for i in range(args.samples):
            before = time.perf_counter_ns()
            conn.request("GET", args.path, headers=headers)
            r = conn.getresponse()
            data = r.read()
            if r.status != 200:
                raise RuntimeError(f"{port} {args.path}: {r.status}")
            samples.append((time.perf_counter_ns() - before) / 1_000)
        conn.close()
        s = sorted(samples)
        p95 = s[math.ceil(len(s) * 0.95) - 1]
        timings[port].append((statistics.median(s), p95, len(s) * 1e6 / sum(s)))
        print(f"round {round_index+1} port={port}: p50={timings[port][-1][0]:.1f}us p95={timings[port][-1][1]:.1f}us req/s={timings[port][-1][2]:.0f}", flush=True)
for port in ports:
    print(port, counts[port], tuple(round(x,1) for x in map(statistics.median, zip(*timings[port]))))
