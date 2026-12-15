"""Build only public starter trees, compare every file to the reviewed inventory."""
import argparse
import json
import os
from pathlib import Path
import subprocess
import tempfile
import sys

from schedule import CONFIG, ROOT, TASKS, canonical, digest
from scorer import require


def inventory(path):
    files = {}
    for item in sorted(path.rglob("*")):
        require(not item.is_symlink())
        if item.is_dir():
            continue
        require(item.is_file() and item.stat().st_nlink == 1)
        name = item.relative_to(path).as_posix()
        require(not {".git", "node_modules", "oracle", "protected", "evidence"} & set(item.parts))
        files[name] = [digest(item.read_bytes()), item.stat().st_mode & 0o111]
    return {"sha256": digest(canonical(files)), "files": files}


def build(arm, path):
    subprocess.run(["bash", ROOT / "fixtures/build.sh", arm, path], check=True,
                   stdout=sys.stderr, env={**os.environ, "GOFLAGS": "-trimpath -buildvcs=false"})
    return inventory(path)


def main():
    parser = argparse.ArgumentParser()
    mode = parser.add_mutually_exclusive_group(required=True)
    mode.add_argument("--inventory", action="store_true")
    mode.add_argument("--verify", action="store_true")
    mode.add_argument("--export", choices=CONFIG["arms"])
    parser.add_argument("--task", choices=TASKS)
    parser.add_argument("--dest", type=Path)
    args = parser.parse_args()
    if args.export:
        require(args.task and args.dest and not args.dest.exists())
    pins = ROOT / "fixtures.json"
    expected = {} if args.inventory else json.loads(pins.read_bytes())
    trees = {}
    observations = []
    with tempfile.TemporaryDirectory() as tmp:
        for arm in ([args.export] if args.export else CONFIG["arms"]):
            path = Path(tmp) / arm
            path.mkdir()
            trees[arm] = build(arm, path)
            if not args.inventory:
                require(trees[arm] == expected[arm])
            if args.verify:
                print(f"public checks {arm} {trees[arm]['sha256']}", flush=True)
                if arm in ("A", "B"):
                    subprocess.run(["node", "scripts/generate.mjs"], cwd=path, check=True)
                    require(inventory(path) == trees[arm])
                subprocess.run(["bash", "public.sh"], cwd=path, check=True,
                               env={**os.environ, "GOWORK": "off", "GOPROXY": "off",
                                    "npm_config_offline": "true"})
                from smoke import check
                observations.append(check(path, arm))
                from application_errors import check as check_application_errors
                check_application_errors(arm, path)
                from compatibility import check as check_compatibility
                check_compatibility(arm, path)
                if arm == "B":
                    sdk = path / "frontend/src/gen/sdk/types.gen.ts"
                    sdk.write_text(sdk.read_text() + "// synthetic drift\n")
                    result = subprocess.run(["node", "harness/contract-harness.mjs", "--check"],
                                            cwd=path, capture_output=True)
                    require(result.returncode == 1 and b"SDK drift detected" in result.stderr)
                    print("Manual gate rejected SDK drift")
                if arm == "C":
                    sdk = path / "frontend/src/gen/sdk"
                    (sdk / "goort-sdk.manifest.json").unlink()
                    result = subprocess.run([path / "bin/goort", "gen", "sdk", "--check",
                                             "--dir=backend", "--entrypoint=tasks-api",
                                             "--auth-scheme=bearer", "--out=frontend/src/gen/sdk"],
                                            cwd=path, capture_output=True)
                    require(result.returncode != 0 and b"goort-sdk.manifest.json" in result.stderr)
                    print("Integrated gate rejected missing SDK manifest")
        if args.verify:
            a, b, c = (trees[k]["files"] for k in "ABC")
            for prefix in ("backend/", "frontend/", "contracts/", "scripts/"):
                common = {name: value for name, value in a.items() if name.startswith(prefix)}
                require(common and all(b.get(name) == value for name, value in common.items()))
            require(a["frontend/package-lock.json"] == c["frontend/package-lock.json"])
            stores = [(Path(tmp) / k / "backend/internal/tasks/store.go").read_text().split("package tasks", 1)[1]
                      for k in CONFIG["arms"]]
            require(len(set(stores)) == 1)
            require(len(observations) == 3 and observations[0] == observations[1] == observations[2])
            print("Matching HTTP success bodies across A/B/C")
        if args.inventory:
            print(json.dumps(trees, sort_keys=True, indent=2))
        if args.export:
            import shutil
            shutil.copytree(Path(tmp) / args.export, args.dest)
            (args.dest / "TASK.txt").write_text(TASKS[args.task]["prompt"] + "\n")


if __name__ == "__main__":
    main()
