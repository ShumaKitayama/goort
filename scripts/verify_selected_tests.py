#!/usr/bin/env python3
"""Fail-closed Go test selector verifier (R06 / P1a0-I01..I03)."""

import argparse
import json
import os
import subprocess
import sys


def verify_stream(lines, expect_names):
    started_all = set()
    passed_all = set()
    started_top = set()
    passed_top = set()
    failed_all = set()
    skipped_all = set()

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
        if not test_name:
            continue
        is_top = "/" not in test_name

        if action == "run":
            started_all.add(test_name)
            if is_top:
                started_top.add(test_name)
        elif action == "pass":
            passed_all.add(test_name)
            if is_top:
                passed_top.add(test_name)
        elif action == "fail":
            failed_all.add(test_name)
        elif action == "skip":
            skipped_all.add(test_name)

    if failed_all:
        print(f"ERROR: failed tests/subtests detected: {sorted(failed_all)}", file=sys.stderr)
        return False

    if skipped_all:
        print(f"ERROR: skipped tests/subtests detected (fail-closed): {sorted(skipped_all)}", file=sys.stderr)
        return False

    incomplete = started_all - passed_all
    if incomplete:
        print(f"ERROR: started tests/subtests did not complete with pass: {sorted(incomplete)}", file=sys.stderr)
        return False

    missing = []
    for name in expect_names:
        if name not in started_top or name not in passed_top:
            missing.append(name)
    if missing:
        print(f"ERROR: expected tests did not execute+pass: {missing} (started={sorted(started_top)}, passed={sorted(passed_top)})", file=sys.stderr)
        return False

    if not passed_top:
        print("ERROR: 0 top-level tests passed", file=sys.stderr)
        return False

    print(f"PASS: verified {len(passed_top)} top-level tests ({', '.join(sorted(passed_top))})")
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
