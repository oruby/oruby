#!/usr/bin/env python3
"""Ibis gate: is a change faster on a real app, beyond the noise?

Runs server variants of one app in alternating rounds (A B A B ...) with the
same load (bench/ibis/loadgen) and reports per variant the median req/s,
p50/p95/p99, errors and RSS, and the difference to the first variant against
the run-to-run spread. A change stays only if it beats the spread on every
app it is meant for.

    gate.py APP.json -v base=pure -v skip=pure:ORUBY_IDIOMS_SKIP=camelize \\
            [-v mri=mri] [--rounds 3] [-c 1] [-d 20] [--warmup 5] [--mix NAME]

A variant is NAME=SERVER[:ENV=VALUE,ENV=VALUE...]: SERVER names an entry of
the config's "servers", the ENV pairs are added to its environment. Compare
variants of one binary (an ORUBY_* switch or a ceiling) to measure a change
alone; compare with "mri" for the gap to MRI.

The config (see bench/ibis/apps/*.json) names, per app:
    port        where the variants listen (one at a time)
    up          path that answers once the app is up
    servers     {"NAME": {"cmd": "shell command", "env": {...}}}; in cmd {port}
                is the port and {here} this directory
    mixes       {"NAME": "mix file"}; the first is the default
    loadgen     loadgen flags: host, cookie, token-page, form-action, form
    after_run   optional shell command after each run (delete written rows)

Every server is started by this script and stopped by it (its process
group), never anything else listening on the port.
"""
import argparse
import json
import os
import re
import signal
import statistics
import subprocess
import sys
import time
import urllib.request

HERE = os.path.dirname(os.path.abspath(__file__))
LINE = re.compile(r"ALL rps=(\d+) p50=([\d.]+) p95=([\d.]+) p99=([\d.]+) \| errors=(\d+)")


def build_loadgen():
    out = os.path.join(HERE, "loadgen", "loadgen")
    src = os.path.join(HERE, "loadgen", "main.go")
    if not os.path.exists(out) or os.path.getmtime(out) < os.path.getmtime(src):
        subprocess.run(["go", "build", "-o", out, "."], cwd=os.path.dirname(src),
                       env=dict(os.environ, GOWORK="off"), check=True)
    return out


def rel(cfg_dir, p):
    return p if os.path.isabs(p) else os.path.join(cfg_dir, p)


def port_busy(port):
    try:
        urllib.request.urlopen(f"http://127.0.0.1:{port}/", timeout=1)
        return True
    except urllib.error.HTTPError:
        return True
    except Exception:
        return False


def wait_up(port, path, proc, timeout=180):
    t0 = time.time()
    while time.time() - t0 < timeout:
        if proc.poll() is not None:
            return False
        try:
            urllib.request.urlopen(f"http://127.0.0.1:{port}{path}", timeout=2).read()
            return True
        except urllib.error.HTTPError:
            return True
        except Exception:
            time.sleep(0.2)
    return False


def rss_mb(pid):
    """RSS of pid and its children, in MB."""
    pids = [str(pid)]
    try:
        kids = subprocess.run(["pgrep", "-P", str(pid)], capture_output=True, text=True).stdout.split()
        pids += kids
        out = subprocess.run(["ps", "-o", "rss=", "-p", ",".join(pids)], capture_output=True, text=True).stdout
        return sum(int(x) for x in out.split()) // 1024
    except Exception:
        return 0


def stop(proc):
    if proc.poll() is None:
        try:
            os.killpg(proc.pid, signal.SIGTERM)
        except ProcessLookupError:
            return
        try:
            proc.wait(15)
        except subprocess.TimeoutExpired:
            os.killpg(proc.pid, signal.SIGKILL)
            proc.wait()


def parse_variant(s, servers):
    name, _, spec = s.partition("=")
    server, _, envs = spec.partition(":")
    if not name or server not in servers:
        sys.exit(f"variant {s!r}: want NAME=SERVER[:ENV=V,...], SERVER one of {sorted(servers)}")
    env = {}
    for kv in filter(None, envs.split(",")):
        k, _, v = kv.partition("=")
        env[k] = v
    return name, server, env


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("config")
    ap.add_argument("-v", "--variant", action="append", required=True)
    ap.add_argument("--rounds", type=int, default=3)
    ap.add_argument("-c", type=int, default=1, help="concurrent clients")
    ap.add_argument("-d", type=int, default=20, help="measured seconds per run")
    ap.add_argument("--warmup", type=int, default=5)
    ap.add_argument("--mix", help="mix name from the config (default: its first)")
    ap.add_argument("--logs", default=os.environ.get("TMPDIR", "/tmp"), help="directory for server logs")
    a = ap.parse_args()

    cfg_path = os.path.abspath(a.config)
    cfg_dir = os.path.dirname(cfg_path)
    cfg = json.load(open(cfg_path))
    port = cfg["port"]
    servers = cfg["servers"]
    variants = [parse_variant(v, servers) for v in a.variant]
    mixes = cfg["mixes"]
    mix_name = a.mix or next(iter(mixes))
    mix = rel(cfg_dir, mixes[mix_name])
    lg = build_loadgen()
    lg_args = [lg, "-url", f"http://127.0.0.1:{port}", "-c", str(a.c), "-d", f"{a.d}s",
               "-warmup", f"{a.warmup}s", "-mix", mix]
    for k, v in cfg.get("loadgen", {}).items():
        lg_args += [f"-{k}", rel(cfg_dir, v) if k == "cookie" else v]

    if port_busy(port):
        sys.exit(f"port {port} is in use: stop that server first (this script stops only its own)")

    print(f"# {cfg.get('name', cfg_path)}: mix {mix_name}, c={a.c}, {a.d}s (+{a.warmup}s warmup), {a.rounds} rounds")
    results = {name: [] for name, _, _ in variants}
    for r in range(1, a.rounds + 1):
        for name, server, extra in variants:
            sv = servers[server]
            env = dict(os.environ, **sv.get("env", {}), **extra)
            cmd = sv["cmd"].replace("{port}", str(port)).replace("{here}", HERE)
            log = os.path.join(a.logs, f"ibis-gate-{cfg.get('name', 'app')}-{name}.log")
            with open(log, "w") as lf:
                proc = subprocess.Popen(["sh", "-c", "exec " + cmd], env=env, stdout=lf, stderr=lf,
                                        start_new_session=True)
            try:
                if not wait_up(port, cfg.get("up", "/up"), proc):
                    print(f"{name} r{r}: server did not come up; log {log}")
                    continue
                out = subprocess.run(lg_args + ["-label", f"{name} r{r}"], capture_output=True, text=True)
                m = LINE.search(out.stdout)
                if not m:
                    print(f"{name} r{r}: no result\n{out.stdout}{out.stderr}")
                    continue
                rps, p50, p95, p99, errs = (float(x) for x in m.groups())
                rss = rss_mb(proc.pid)
                results[name].append((rps, p50, p95, p99, errs, rss))
                print(f"{name:>12} r{r}  rps {rps:6.0f}  p50 {p50:6.1f}  p95 {p95:6.1f}  p99 {p99:6.1f}  errors {errs:.0f}  RSS {rss} MB")
            finally:
                stop(proc)
                if cfg.get("after_run"):
                    subprocess.run(cfg["after_run"], shell=True)
            time.sleep(1)

    print("\n# medians (spread = max-min of req/s over rounds)")
    base = None
    for name, _, _ in variants:
        rows = results[name]
        if not rows:
            print(f"{name:>12}  no results")
            continue
        med = [statistics.median(c) for c in zip(*rows)]
        rpss = [x[0] for x in rows]
        spread = max(rpss) - min(rpss)
        line = (f"{name:>12}  rps {med[0]:6.1f} ±{spread / 2:4.1f}  p50 {med[1]:6.1f} ms  p95 {med[2]:6.1f}"
                f"  p99 {med[3]:6.1f}  errors {med[4]:.0f}  RSS {med[5]:.0f} MB")
        if base is None:
            base = (med, rpss)
        else:
            d = med[0] - base[0][0]
            # beats the noise when no round of one overlaps any of the other
            apart = min(rpss) > max(base[1]) or max(rpss) < min(base[1])
            verdict = "beats noise" if apart else "within noise"
            line += f"  | {d / base[0][0] * 100:+.1f}% req/s, p50 {med[1] - base[0][1]:+.1f} ms ({verdict})"
        print(line)


if __name__ == "__main__":
    main()
