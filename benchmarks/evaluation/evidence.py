"""Check recorded public evidence against the implementation and working tree."""
import json
import re
import subprocess
from pathlib import Path

from schedule import ROOT, digest
from scorer import require

REPO = ROOT.parents[1]
OUT = REPO / "docs/evidence/p1b3a"


def git(*args):
    return subprocess.check_output(["git", *args], cwd=REPO).decode().strip()


def audit():
    manifest = json.loads((OUT / "evidence-manifest.json").read_bytes())
    for kind in ("baseline", "implementation"):
        rev = manifest[kind]["commit"]
        require(re.fullmatch("[0-9a-f]{40}", rev))
        require(git("rev-parse", rev + "^{tree}") == manifest[kind]["tree"])
    rev = manifest["implementation"]["commit"]
    require(not git("diff", "--name-only", rev, "--", "benchmarks/evaluation",
                    "scripts/verify_p1b3a.sh", "docs/rfc", "docs/adr"))
    require(manifest["files"] == {p.name: digest(p.read_bytes()) for p in OUT.iterdir()
                                  if p.name != "evidence-manifest.json"})
    leak = re.compile(rb"private-canary|TASKS_SYNTHETIC_SECRET|-----BEGIN .*PRIVATE KEY|"
                      rb"gh[pousr]_[a-zA-Z0-9]{30,}|sk-[a-zA-Z0-9_-]{30,}|Authorization: Bearer ", re.I)
    for log in OUT.glob("*.log"):
        require(not leak.search(log.read_bytes()))
    matrix = json.loads((OUT / "test-matrix.json").read_bytes())
    require({f"EXP-P0{i}" for i in range(1, 6)} <= {row["id"] for row in matrix})
    for arm in "ABC":
        field = "title" if arm == "C" else "detail"
        for status, code in ((400, "invalid"), (404, "missing")):
            app = [r for r in matrix if r["id"] == f"TA-app-{arm}-{status}"]
            require(len(app) == 1 and app[0]["status"] == "PASS")
            require(app[0]["observed"] ==
                    f"T-A {arm} {status} {code} via {field}, declaration and wire negatives OK")
        auth = [r for r in matrix if r["id"] == f"TA-auth-{arm}"]
        require(len(auth) == 1 and auth[0]["status"] == "PASS")
        require(auth[0]["observed"] ==
                f"T-A {arm} 401x2 unauthenticated, 403x3 forbidden, declaration and wire negatives OK")
        panels = [r for r in matrix if r["id"] == f"P04-controls-{arm}"]
        require(len(panels) == 1 and panels[0]["status"] == "NOT_RUN")
        require(panels[0]["exit"] is None and panels[0]["observed"] is None)
        for pair in ("old_old", "old_new", "new_old", "new_new"):
            matches = [r for r in matrix if r["id"] == f"TC-{arm}-{pair}"]
            require(len(matches) == 1 and matches[0]["status"] == "PASS")
            require(matches[0]["observed"] == f"T-C {arm} {pair} list and malformed fields OK")
    for row in matrix:
        require(row["status"] in ("PASS", "NOT_RUN", "BLOCKED", "FAIL"))
        if row["status"] == "PASS":
            require(row["exit"] == 0 and row["observed"] and row["commit"] == rev)
            require(row["observed"] in (OUT / row["log"]).read_text())
    print("Recorded hashes, Git trees, matrix references and log sentinel scan OK")


if __name__ == "__main__":
    audit()
