#!/usr/bin/env python3
"""Find the highest rate at which katana-verifier keeps p99 under 1 ms, run after run.

    ladder.py <bin dir> <seconds> <gogc>:<rate>,<rate>,...  [...]
    ladder.py /tmp/kb 60 100:60000,50000,40000 1600:80000,70000,60000

<bin dir> holds katana-bench, katana-verifier and keys/ (see README.md). Each
rate, highest first, gets five runs with a fresh verifier; the first run with
p99 over 1 ms or a failed request ends it and the next rate down is tried. So
the answer is the first rate that passes five times out of five.

Every run is saved in bench/results, passed or not. A run is void (kept as
.void, out of the table) only because of the machine, never because of its
result: it slept, was unplugged, or, on Linux with LIMIT set, other programs
used more than that many cores on average.

On Linux the verifier is pinned to cores 0-1 and the generator to cores 2-3 of
a 4-core, 8-thread machine, both at nice 5.
"""
import glob
import json
import os
import platform
import resource
import subprocess
import sys
import time
import urllib.request

RUNS, TARGET_US, MAX_VOID = 5, 1000, 8
ADDR = "127.0.0.1:18090"
MAC = platform.system() == "Darwin"
LIMIT = float(os.environ.get("LIMIT", "0"))
ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
OUT = os.environ.get("OUT", ROOT + "/bench/results")


def sh(command):
    return subprocess.run(command, shell=True, capture_output=True, text=True).stdout.strip()


def plugged_in():
    if MAC:
        return "'AC Power'" in sh("pmset -g batt")
    return "0" not in sh("cat /sys/class/power_supply/A*/online").split()


def machine_cpu():
    """CPU seconds the whole machine has used (Linux)."""
    v = [int(x) for x in open("/proc/stat").readline().split()[1:9]]
    return (sum(v) - v[3] - v[4]) / os.sysconf("SC_CLK_TCK")


def process_cpu(pid):
    v = open(f"/proc/{pid}/stat").read().rsplit(")", 1)[1].split()
    return (int(v[11]) + int(v[12])) / os.sysconf("SC_CLK_TCK")


def children_cpu():
    r = resource.getrusage(resource.RUSAGE_CHILDREN)
    return r.ru_utime + r.ru_stime


def pin(cpus):
    return [] if MAC else ["nice", "-n", "5", "taskset", "-c", cpus]


def setup():
    if MAC:
        low = "on" if sh("pmset -g | grep lowpowermode").endswith("1") else "off"
        return f"load generator on the same Mac, over loopback; plugged in, Low Power Mode {low}"
    governor = sh("cat /sys/devices/system/cpu/cpu0/cpufreq/scaling_governor")
    return ("verifier pinned to cores 0-1, load generator to cores 2-3 of the same machine, "
            f"over loopback; plugged in, {governor} governor, nice 5")


def run(bins, seconds, gogc, rate):
    """One run. True if it passed, False if not, None if it is void."""
    conf = "default settings" if gogc == "100" else "GOGC=" + gogc
    verifier = subprocess.Popen(
        pin("0,1,4,5") + [bins + "/katana-verifier", "-addr", ADDR, "-issuer", "https://bench.katana.local",
                          "-jwks", bins + "/keys/jwks.json", "-audience", "bench"],
        env={**os.environ, "GOGC": gogc}, stderr=subprocess.DEVNULL)
    try:
        for _ in range(50):
            try:
                urllib.request.urlopen(f"http://{ADDR}/health", timeout=1)
                break
            except OSError:
                time.sleep(0.1)
        before, start = set(glob.glob(OUT + "/*.json")), time.time()
        if not MAC:
            cpu = machine_cpu() - process_cpu(verifier.pid) - children_cpu()
        bench = subprocess.run(
            pin("2,3,6,7") + [bins + "/katana-bench", "http", "-keys", bins + "/keys", "-url", f"http://{ADDR}/v1/verify",
                              "-rate", str(rate), "-warmup", "5s" if seconds > 10 else "1s", "-duration", f"{seconds}s",
                              "-out", OUT, "-note", f"verifier: {conf}; {setup()}"],
            cwd=ROOT, capture_output=True, text=True)
        took = time.time() - start
        others = 0 if MAC else (machine_cpu() - process_cpu(verifier.pid) - children_cpu() - cpu) / took
    finally:
        verifier.terminate()
        verifier.wait()
    new = set(glob.glob(OUT + "/*.json")) - before
    if bench.returncode or not new:
        sys.exit("katana-bench failed: " + bench.stderr[-300:])
    path = new.pop()
    h = json.load(open(path))["http"]
    lat = h["latency_us"]
    why = ("it slept" if took > seconds + 15 else "unplugged" if not plugged_in()
           else "disturbed" if LIMIT and others > LIMIT else "")
    print(f"{time.strftime('%T')} {conf} {rate}/s: p50 {lat['p50']} p99 {lat['p99']} p99.9 {lat['p99_9']} max {lat['max']} µs"
          f" | failed {h['failed']} | send lag p99 {h['send_lag_us']['p99']}"
          + ("" if MAC else f" | others {others:.2f} cores") + (f" | VOID: {why}" if why else ""), flush=True)
    if why:
        os.rename(path, path + ".void")
        return None
    return lat["p99"] < TARGET_US and h["failed"] == 0


def main():
    bins, seconds, ladders = os.path.abspath(sys.argv[1]), int(sys.argv[2]), sys.argv[3:]
    os.makedirs(OUT, exist_ok=True)
    void = 0
    for ladder in ladders:
        gogc, rates = ladder.split(":")
        for rate in rates.split(","):
            passed = 0
            while passed < RUNS:
                ok = run(bins, seconds, gogc, int(rate))
                if ok is None:
                    void += 1
                    if void == MAX_VOID or not plugged_in():
                        sys.exit("stopping: the machine isn't fit to measure on")
                    time.sleep(10)
                elif ok:
                    passed += 1
                else:
                    break
            print(f"   GOGC={gogc} {rate}/s: {passed} of {RUNS} under {TARGET_US / 1000:g} ms", flush=True)
            if passed == RUNS:
                break


if __name__ == "__main__":
    if len(sys.argv) < 4:
        sys.exit(__doc__)
    main()
