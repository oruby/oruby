import http.client, hashlib, statistics, sys, time
ports = [int(p) for p in sys.argv[1:]]
counts, timings = {}, {}
for port in ports:
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
    for i in range(200):
        conn.request("GET", "/up")
        response = conn.getresponse()
        data = response.read()
        if response.status != 200:
            raise RuntimeError(f"{port} /up: {response.status}, {data[:1000]!r}")
    counts[port] = (len(data), hashlib.sha256(data).hexdigest()[:16])
    timings[port] = []
    conn.close()
if len(set(counts.values())) > 1:
    raise RuntimeError(f"body mismatch: {counts}")
for round_index in range(3):
    for port in (ports if round_index % 2 == 0 else ports[::-1]):
        conn = http.client.HTTPConnection("127.0.0.1", port, timeout=10)
        samples = []
        for i in range(2000):
            before = time.perf_counter_ns()
            conn.request("GET", "/up")
            r = conn.getresponse()
            data = r.read()
            if r.status != 200:
                raise RuntimeError(f"{port} /up: {r.status}")
            samples.append((time.perf_counter_ns() - before) / 1_000)
        conn.close()
        s = sorted(samples)
        timings[port].append((statistics.median(s), s[1899], 2e9 / sum(s)))
        print(f"round {round_index+1} port={port}: p50={timings[port][-1][0]:.1f}us p95={timings[port][-1][1]:.1f}us req/s={timings[port][-1][2]:.0f}", flush=True)
for port in ports:
    print(port, counts[port], tuple(round(x,1) for x in map(statistics.median, zip(*timings[port]))))
