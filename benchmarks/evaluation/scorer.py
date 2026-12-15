"""Reviewer-side signed envelopes. Never execute the candidate here."""
import hmac
import json
import math
import re
import subprocess
from pathlib import Path

from schedule import CONFIG, ROOT, TASKS, canonical, digest, schedule

PLAN = {row["id"]: row for row in schedule()}
STATUS = {"completed", "timeout", "refusal", "budget", "failed", "not_run", *CONFIG["exclude"]}


def require(condition):
    if not condition:
        raise ValueError("invalid evaluation evidence")


def strict_json(data):
    def unique(pairs):
        result = dict(pairs)
        require(len(pairs) == len(result))
        return result

    return json.loads(data, object_pairs_hook=unique, parse_constant=lambda _: require(False))


def bindings(run_id, synthetic):
    require(type(run_id) is str and run_id in PLAN)
    row = PLAN[run_id]
    oracle = CONFIG["oracle"]
    if synthetic:
        oracle = {k: digest(("synthetic/" + k).encode()) for k in oracle}
        oracle["sha256"] = digest((ROOT / "synthetic-oracle").read_bytes())
    else:
        require(set(oracle) == {"identity", "sha256", "protectedBaseline"})
        require(all(type(v) is str and v.strip() for v in oracle.values()))
        for name in ("sha256", "protectedBaseline"):
            require(re.fullmatch("[a-f0-9]{64}", oracle[name]))
    return dict(**row, synthetic=synthetic, oracle=oracle, scorer=CONFIG["scorer"],
                scorer_digest=digest((ROOT / "scorer.py").read_bytes()),
                model=digest(canonical(CONFIG["agent"])),
                config=digest((ROOT / "config.json").read_bytes()),
                task_digest=digest(canonical(TASKS[row["task"]])),
                fixture=strict_json((ROOT / "fixtures.json").read_bytes())[row["arm"]]["sha256"])


def signature(record, key):
    require(type(key) is bytes and len(key) >= 32)
    return hmac.digest(key, canonical(record), "sha256").hex()


def evaluate(data, key, *, synthetic=False):
    envelope = strict_json(data)
    require(type(envelope) is dict and set(envelope) == {"record", "mac"})
    r = envelope["record"]
    require(type(r) is dict and "id" in r and type(envelope["mac"]) is str)
    require(hmac.compare_digest(signature(r, key), envelope["mac"]))
    bound = bindings(r["id"], synthetic)
    require(set(r) == set(bound) | {"status", "checks", "start", "end", "commands",
                                    "patch", "artifacts", "metrics", "regressions"})
    require(canonical({k: r[k] for k in bound}) == canonical(bound))
    status = r["status"]
    require(type(status) is str and status in STATUS)
    for name in ("start", "end"):
        require(type(r[name]) is int and r[name] >= 0)
    elapsed = r["end"] - r["start"]
    limit = CONFIG["agent"]["seconds"]
    require(elapsed >= limit if status == "timeout" else 0 <= elapsed <= limit)
    require(type(r["artifacts"]) is dict and set(r["artifacts"]) == {"transcript", "report"})
    for sha in [r["patch"], *r["artifacts"].values()]:
        require(re.fullmatch("[0-9a-f]{64}", sha))
    require(type(r["commands"]) is list)
    for cmd in r["commands"]:
        require(type(cmd) is dict and set(cmd) == {"command_sha256", "exit"})
        require(re.fullmatch("[0-9a-f]{64}", cmd["command_sha256"]))
        require(type(cmd["exit"]) is int and 0 <= cmd["exit"] <= 255)
    for field in ("metrics", "regressions"):
        require(type(r[field]) is dict and set(r[field]) == set(CONFIG[field]))
    for n in r["metrics"].values():
        require(n is None or (type(n) in (int, float) and math.isfinite(n) and n >= 0))
    for flag in r["regressions"].values():
        require(flag is None or type(flag) is bool)
    checks = r["checks"]
    require(type(checks) is dict)
    usage = r["metrics"]
    for k in CONFIG["counts"]:
        require(usage[k] is None or type(usage[k]) is int)
    for subset, total in (("cache", "input"), ("reasoning", "output")):
        if usage[subset] is not None and usage[total] is not None:
            require(usage[subset] <= usage[total])
    report = {k: r[k] for k in ("id", "checks", "regressions")}
    require(r["artifacts"]["report"] == digest(canonical(report)))
    if status != "completed":
        require(not checks and all(v is None for v in r["regressions"].values()))
        return r, status.upper(), None
    task = TASKS[r["task"]]
    require(set(checks) == set(task["mandatory"] + task["secondary"]))
    require(all(type(v) is bool for v in checks.values()))
    require(all(type(v) is bool for v in r["regressions"].values()))
    require(r["commands"] and elapsed > 0)
    require(r["commands"][-1] == dict(
        command_sha256=digest(canonical([bound["oracle"]["sha256"], r["id"]])), exit=0))
    require(all(usage[k] is not None for k in ("input", "output", "calls")))
    require(len(r["commands"]) - 1 <= usage["calls"] <= CONFIG["agent"]["calls"])
    require(usage["input"] + usage["output"] <= CONFIG["agent"]["tokens"])
    ok = all(checks[k] for k in task["mandatory"]) and not any(r["regressions"].values())
    credit = sum(checks[k] for k in task["secondary"])
    return r, "PASS" if ok else ("PARTIAL" if any(checks.values()) else "FAIL"), credit


def run_oracle(executable, run_id, *, synthetic=False):
    """Trusted, self-contained reviewer executable. Receives only an opaque run ID."""
    pin = bindings(run_id, synthetic)["oracle"]["sha256"]
    path = Path(executable).resolve(strict=True)
    require(digest(path.read_bytes()) == pin)
    result = subprocess.run([path, run_id], cwd=path.parent, env={"PATH": "/usr/bin:/bin"},
                            stdin=subprocess.DEVNULL, stdout=subprocess.PIPE,
                            stderr=subprocess.DEVNULL, timeout=300, check=True)
    report = strict_json(result.stdout)
    require(type(report) is dict and set(report) == {"id", "checks", "regressions"})
    require(report["id"] == run_id)
    return report
