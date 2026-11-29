"""Compare the same Rails requests across local images using HTTP keep-alive."""

import argparse
import http.client
import json
import statistics
from time import perf_counter_ns
from urllib.parse import urlsplit


def request(connection, path):
    connection.request("GET", path, headers={"Accept": "application/json"})
    with connection.getresponse() as response:
        payload = response.read()
        if response.status != 200 or response.headers.get_content_type() != "application/json":
            raise RuntimeError(f"{path}: HTTP {response.status} {payload!r}")
        return payload


parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument("targets", nargs="+", metavar="LABEL=HTTP_URL")
parser.add_argument("--requests", type=int, default=300)
parser.add_argument("--rounds", type=int, default=3)
parser.add_argument("--warmup", type=int, default=50)
args = parser.parse_args()
if min(args.requests, args.rounds) < 1 or args.warmup < 0:
    parser.error("requests and rounds must be positive, and warmup must be nonnegative")

targets = {}
for target in args.targets:
    label, _, address = target.partition("=")
    url = urlsplit(address)
    if url.scheme != "http" or not url.hostname or not label or label in targets:
        parser.error(f"invalid target {target!r}")
    targets[label] = http.client.HTTPConnection(url.hostname, url.port, timeout=10)

try:
    print("Target          Route         Median ms    P95 ms    Requests/s")
    for path in ("/health", "/posts"):
        samples = {label: [] for label in targets}
        expected = None
        for connection in targets.values():
            body = json.loads(request(connection, path))
            if expected is None:
                expected = body
            elif body != expected:
                raise RuntimeError(f"{path}: targets returned different JSON")
            for _ in range(args.warmup):
                request(connection, path)
        labels = list(targets)
        for round_index in range(args.rounds):
            offset = round_index % len(labels)
            for label in labels[offset:] + labels[:offset]:
                for _ in range(args.requests):
                    start = perf_counter_ns()
                    request(targets[label], path)
                    samples[label].append((perf_counter_ns() - start) / 1_000_000)
        for label, durations in samples.items():
            median = statistics.median(durations)
            p95 = sorted(durations)[(len(durations) * 95 + 99) // 100 - 1]
            rate = len(durations) * 1000 / sum(durations)
            print(f"{label:<15} {path:<12} {median:10.3f} {p95:9.3f} {rate:13.1f}")
finally:
    for connection in targets.values():
        connection.close()
