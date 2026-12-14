"""Public synthetic evidence only. No credential, model or private test required."""
import json
import secrets
import unittest
from collections import Counter
from pathlib import Path

from aggregate import aggregate
from schedule import CONFIG, ROOT, TASKS, canonical, digest, schedule
from scorer import PLAN, bindings, evaluate, run_oracle, signature

KEY = secrets.token_bytes(32)


def example(run="T-B-1-A", status="completed"):
    r = bindings(run, True)
    task = TASKS[r["task"]]
    result = dict(**r, start=1000, end=2801 if status == "timeout" else 1010, status=status,
                commands=[{"command_sha256": digest(b"synthetic"), "exit": 0}],
                patch=digest(b"patch"), artifacts={k: digest(k.encode()) for k in ("transcript", "report")},
                metrics={k: None for k in CONFIG["metrics"]},
                regressions={k: False if status == "completed" else None for k in CONFIG["regressions"]},
                checks={k: True for k in task["mandatory"] + task["secondary"]}
                if status == "completed" else {})


    result["metrics"].update(calls=0, input=10, output=10)
    result["commands"] = [dict(command_sha256=digest(canonical([r["oracle"]["sha256"], run])),
                               exit=0)] if status == "completed" else []
    return result


def seal(r):
    report = {k: r[k] for k in ("id", "checks", "regressions")}
    r = r | {"artifacts": r["artifacts"] | {"report": digest(canonical(report))}}
    return canonical(dict(record=r, mac=signature(r, KEY)))


def score(r):
    return evaluate(seal(r), KEY, synthetic=True)[1]


class Protocol(unittest.TestCase):
    def test_mutants(self):
        from controls import cases, detects, rates
        original = {"id": "1", "title": "First"}
        signals = {k: detects(r, original) for k, r in cases(original)}
        self.assertEqual(rates(signals), dict(fn=0, defects=3, fp=0, legal=2))
        self.assertEqual(rates(dict.fromkeys(signals, False))["fn"], 3)
        self.assertEqual(rates(dict.fromkeys(signals, True))["fp"], 2)
        with self.assertRaises(ValueError):
            rates({})

    def test_schedule(self):
        rows = list(schedule())
        self.assertEqual(rows, json.loads((ROOT / "schedule.json").read_bytes()))
        self.assertNotEqual(rows, list(schedule(2404)))
        self.assertEqual(len(rows), 45)
        self.assertEqual(set(PLAN), {f"T-{t}-{i}-{a}" for t in "ABC" for i in range(1, 6) for a in "ABC"})
        for i in range(0, 45, 3):
            self.assertEqual(len({(r["task"], r["block"]) for r in rows[i:i+3]}), 1)
        for i in range(3):
            self.assertEqual(Counter(r["arm"] for r in rows[i::3]), dict(A=5, B=5, C=5))

    def test_all_invariants(self):
        for run in PLAN:
            r = example(run)
            self.assertEqual(score(r), "PASS")
            for check in TASKS[r["task"]]["mandatory"]:
                self.assertEqual(score(dict(r, checks={**r["checks"], check: False})), "PARTIAL")
            self.assertEqual(score(dict(r, checks=dict.fromkeys(r["checks"], False))), "FAIL")
            self.assertEqual(score(example(run, "not_run")), "NOT_RUN")

    def test_authenticated_transport(self):
        r = example()
        report = run_oracle(ROOT / "synthetic-oracle", r["id"], synthetic=True)
        self.assertEqual(evaluate(seal(r | report), KEY, synthetic=True)[1:], ("PASS", 1))
        with self.assertRaises(ValueError):
            run_oracle(Path(__file__), r["id"], synthetic=True)
        with self.assertRaises(ValueError):
            run_oracle(ROOT / "synthetic-oracle", r["id"])
        with self.assertRaises(ValueError):
            evaluate(seal(r), KEY)

    def test_archive(self):
        import tempfile
        from supervisor import attest
        with tempfile.TemporaryDirectory() as tmp:
            archive = Path(tmp)
            r = example()
            r["metrics"]["calls"] = 1
            meta = {k: r[k] for k in ("id", "status", "start", "end", "metrics")}
            (archive / "session.json").write_bytes(canonical(meta | {"exits": [0]}))
            assignment = bindings(r["id"], True)
            (archive / "assignment.json").write_bytes(canonical(assignment))
            for name in ("command-0", "patch", "transcript"):
                (archive / name).write_text("private-canary")
            sealed = attest(archive, ROOT / "synthetic-oracle", KEY, synthetic=True)
            self.assertNotIn(b"private-canary", sealed)
            self.assertEqual(evaluate(sealed, KEY, synthetic=True)[1], "PASS")
            with self.assertRaises(ValueError):
                attest(archive, Path(__file__), KEY, synthetic=True)
            self.assertEqual(json.loads((archive / "oracle-incident.json").read_bytes())["id"], r["id"])
            extra = archive / "command-1"
            extra.write_text("unexpected")
            with self.assertRaises(ValueError):
                attest(archive, ROOT / "synthetic-oracle", KEY, synthetic=True)
            extra.unlink()
            (archive / "assignment.json").write_bytes(canonical(assignment | {"block": True}))
            with self.assertRaises(ValueError):
                attest(archive, ROOT / "synthetic-oracle", KEY, synthetic=True)

    def test_forgery(self):
        data = seal(example())
        for bad in (data[:-1], b"{}", b"NaN", data.replace(b"true", b"false"),
                    data.replace(b'"start":', b'"start":1,"start":')):
            with self.assertRaises(ValueError):
                evaluate(bad, KEY, synthetic=True)
        with self.assertRaises(ValueError):
            evaluate(data, secrets.token_bytes(32), synthetic=True)

    def test_wrong_binding_or_incomplete(self):
        r = example()
        for k in ("fixture", "config", "model", "scorer", "scorer_digest", "task_digest", "oracle", "arm", "seed"):
            with self.assertRaises(ValueError):
                score(r | {k: digest(b"wrong")})
        for change in (dict(status="skipped"), dict(checks={}), dict(commands=[]),
                       dict(metrics={}), dict(artifacts={}), dict(end=999),
                       dict(checks=r["checks"] | {"tenant": "SKIP"}),
                       dict(commands=[dict(command_sha256=digest(b"x"), exit=1)]),
                       dict(regressions=r["regressions"] | {"security": None}),
                       dict(metrics=r["metrics"] | {"calls": 101}),
                       dict(metrics=r["metrics"] | {"output": None, "input": 999999}),
                       dict(commands=[dict(command_sha256=digest(b"x"), exit=0)]),
                       dict(metrics=r["metrics"] | {"input": 200000, "output": 1}),
                       dict(metrics=r["metrics"] | {"input": 2, "cache": 3}),
                       dict(metrics=r["metrics"] | {"cpu_ms": False})):
            with self.assertRaises(ValueError):
                score(r | change)

    def test_regressions_and_budget(self):
        r = example()
        self.assertEqual(score(r | {"regressions": r["regressions"] | {"security": True}}), "PARTIAL")
        with self.assertRaises(ValueError):
            score(example(status="timeout") | {"regressions": r["regressions"]})
        with self.assertRaises(ValueError):
            score(example(status="failed") | {"metrics": r["metrics"] | {"input": 1.5}})
        with self.assertRaises(ValueError):
            evaluate(canonical(dict(record=r, mac=signature(r, KEY))), KEY, synthetic=True)

    def test_aggregation(self):
        records = [seal(example(f"T-B-{i}-A", s)) for i, s in enumerate(
            ("completed", "timeout", "provisioning", "refusal"), 1)]
        summary = aggregate(records, KEY, synthetic=True)
        cell = summary["cells"]["T-B/A"]
        self.assertEqual((cell["rate"], cell["all_planned_rate"]), (0.25, 0.2))
        self.assertEqual(cell["counts"]["MISSING"], 1)
        self.assertEqual(cell["metrics"]["cache"], dict(n=0, missing=4, median=None))
        self.assertEqual(cell["regressions"]["security"]["observed"], 1)
        self.assertEqual(cell["censored_seconds"]["n"], 2)
        self.assertEqual(cell["secondary"]["median"], 2)
        self.assertEqual(summary["pairs"]["T-B/A-B"], {"10": 1, "00": 3, "excluded": 1})
        for errors, latency, eligible in [(1, 90, 0), (0, 101, 0), (0, 100, 1)]:
            r = example()
            r["metrics"].update(non_2xx=errors, p99_ms=latency)
            data = aggregate([seal(r)], KEY, synthetic=True)
            self.assertEqual(data["cells"]["T-B/A"]["comparable_resources"]["p99_ms"]["n"], eligible)
        with self.assertRaises(ValueError):
            aggregate(records*2, KEY, synthetic=True)


if __name__ == "__main__":
    unittest.main(verbosity=2)
