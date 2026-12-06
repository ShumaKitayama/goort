#!/usr/bin/env python3
"""Fail-closed Go test selector verifier (R06 / P1a0-I01..I03)."""

import argparse
import json
import os
import subprocess
import sys


def verify_stream(lines, expect_names):
    started = set()
    passed = set()
    failed = set()
    skipped = set()

    for idx, raw in enumerate(lines, 1):
        line = raw.strip()
        if not line:
            continue
        try:
            ev = json.loads(line)
        except json.JSONDecodeError as exc:
            print(f"ERROR: malformed test2json line {idx}: {exc}: {line[:120]}", file=sys.stderr)
            return False

        test_name = ev.get("Test", "")
        action = ev.get("Action", "")
        if not test_name or "/" in test_name:
            continue

        if action == "run":
            started.add(test_name)
        elif action == "pass":
            passed.add(test_name)
        elif action == "fail":
            failed.add(test_name)
        elif action == "skip":
            skipped.add(test_name)

    if failed:
        print(f"ERROR: failed tests detected: {sorted(failed)}", file=sys.stderr)
        return False

    missing = []
    for name in expect_names:
        if name not in started or name not in passed or name in skipped:
            missing.append(name)
    if missing:
        print(f"ERROR: expected tests did not execute+pass: {missing} (started={sorted(started)}, passed={sorted(passed)}, skipped={sorted(skipped)})", file=sys.stderr)
        return False

    if not passed:
        print(f"ERROR: 0 top-level tests passed (skipped={sorted(skipped)})", file=sys.stderr)
        return False

    print(f"PASS: verified {len(passed)} top-level tests ({', '.join(sorted(passed))})")
    return True


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--dir", default=".")
    ap.add_argument("--pkg", default=".")
    ap.add_argument("--run", default=".")
    ap.add_argument("--expect", default="", help="comma-separated top-level test names required to pass")
    ap.add_argument("--json-input", default="", help="optional pre-recorded test2json file for self-testing")
    args = ap.parse_args()

    expect_names = [x.strip() for x in args.expect.split(",") if x.strip()]

    if args.json_input:
        with open(args.json_input, "r", encoding="utf-8") as f:
            ok = verify_stream(f.readlines(), expect_names)
        sys.exit(0 if ok else 1)

    env = os.environ.copy()
    env["GOWORK"] = "off"
    cmd = ["go", "test", "-mod=readonly", "-count=1", "-json", args.pkg, "-run", args.run]
    proc = subprocess.run(cmd, cwd=args.dir, env=env, text=True, capture_output=True)
    if proc.returncode != 0:
        sys.stderr.write(proc.stderr)
        sys.stderr.write(proc.stdout)
        print(f"ERROR: go test exited with {proc.returncode}", file=sys.stderr)
        sys.exit(proc.returncode)

    ok = verify_stream(proc.stdout.splitlines(), expect_names)
    sys.exit(0 if ok else 1)


if __name__ == "__main__":
    main()
