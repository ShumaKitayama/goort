"""Aggregate authenticated records against the full schedule."""
import argparse
import json
import math
import statistics
from collections import Counter
from itertools import combinations
from pathlib import Path

from schedule import CONFIG, TASKS
from scorer import PLAN, evaluate, require


def wilson(x, n):
    if not n:
        return None
    z = 1.96
    center = x + z*z/2
    radius = z * math.sqrt(x*(1-x/n) + z*z/4)
    return [max(0, (center-radius)/(n+z*z)), min(1, (center+radius)/(n+z*z))]


def describe(values):
    present = [v for v in values if v is not None]
    return {"n": len(present), "missing": len(values)-len(present),
            "median": statistics.median(present) if present else None}


def aggregate(records, key, *, synthetic=False):
    seen, credits = {}, {}
    for data in records:
        r, result, credit = evaluate(data, key, synthetic=synthetic)
        require(r["id"] not in seen)
        credits[r["id"]] = credit
        seen[r["id"]] = (r, result)
    cells, pairs = {}, {}
    for task in TASKS:
        for arm in CONFIG["arms"]:
            ids = [i for i, row in PLAN.items() if row["task"] == task and row["arm"] == arm]
            rows = [seen.get(i, (None, "MISSING")) for i in ids]
            counts = Counter(s for _, s in rows)
            n = len(ids) - sum(counts[c.upper()] for c in CONFIG["exclude"])
            x = counts["PASS"]
            included = [(r, s) for r, s in rows if s.lower() not in CONFIG["exclude"]]
            comparable = [r for r, s in included if s == "PASS" and r["metrics"]["non_2xx"] == 0
                          and r["metrics"]["p99_ms"] is not None and r["metrics"]["p99_ms"] <= 100]
            cells[task + "/" + arm] = dict(
                planned=len(ids), counts=counts, denominator=n, rate=x/n if n else None,
                all_planned_rate=x/len(ids), wilson95=wilson(x, n),
                verified_seconds=describe([r["end"]-r["start"] for r, s in included if s == "PASS"]),
                censored_seconds=describe([r["end"]-r["start"] for r, s in included
                                           if r and s not in ("PASS", "NOT_RUN")]),
                absent_times=counts["MISSING"] + counts["NOT_RUN"],
                secondary=describe([credits[r["id"]] if r else None for r, _ in included]),
                metrics={k: describe([r["metrics"][k] if r else None for r, _ in included])
                         for k in CONFIG["metrics"] if k not in CONFIG["resources"]},
                comparable_resources={k: describe([r["metrics"][k] for r in comparable])
                                      for k in CONFIG["resources"]},
                regressions={k: dict(events=sum(v is True for v in flags),
                                     observed=sum(v is not None for v in flags))
                             for k in CONFIG["regressions"]
                             for flags in [[r["regressions"][k] for r, _ in included if r and r["status"] == "completed"]]})
        for a, b in combinations(CONFIG["arms"], 2):
            outcomes = Counter()
            for block in range(1, CONFIG["repeats"]+1):
                statuses = [seen.get(f"{task}-{block}-{arm}", (None, "MISSING"))[1]
                            for arm in (a, b)]
                if any(s.lower() in CONFIG["exclude"] for s in statuses):
                    outcomes["excluded"] += 1
                else:
                    outcomes["".join("1" if s == "PASS" else "0" for s in statuses)] += 1
            pairs[f"{task}/{a}-{b}"] = outcomes
    return dict(synthetic=synthetic, cells=cells, pairs=pairs)


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--key", type=Path, required=True)
    parser.add_argument("records", nargs="+", type=Path)
    args = parser.parse_args()
    print(json.dumps(aggregate((p.read_bytes() for p in args.records), args.key.read_bytes())))
