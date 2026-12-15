"""Exercise actual generated clients against both public list server revisions."""
import os
import shutil
import subprocess
import tempfile
from pathlib import Path

from scorer import require
from smoke import port, serve


def check(arm, starter):
    env = {**os.environ, "GOWORK": "off", "GOPROXY": "off"}

    def run(*args, cwd=starter):
        subprocess.run(args, cwd=cwd, env=env, check=True, timeout=120)

    # Mutate only a disposable copy. Keep the original server and SDK intact.
    with tempfile.TemporaryDirectory() as tmp:
        work = Path(tmp)
        shutil.copytree(starter / "backend", work / "backend",
                        ignore=shutil.ignore_patterns(".goort"))
        source = work / "backend/internal/tasks/store.go"
        text = source.read_text()
        field = 'Title string `json:"title"`'
        seed = 'ID: "task-alpha-1",'
        require(text.count(field) == text.count(seed) == 1)
        declaration = ('Description *string `json:"description,omitzero"`' if arm == "C"
                       else 'Description string `json:"description,omitempty"`')
        value = 'new("Public addition")' if arm == "C" else '"Public addition"'
        source.write_text(text.replace(field, field + "\n\t" + declaration)
                          .replace(seed, seed + f" Description: {value},"))
        if arm == "C":
            run(starter / "bin/goort", "gen", "sdk", "--dir=backend", "--entrypoint=tasks-api",
                "--auth-scheme=bearer", "--out=frontend/src/gen/sdk", cwd=work)
        else:
            shutil.copytree(starter / "scripts", work / "scripts")
            run("node", "scripts/generate.mjs", cwd=work)
        frontend = starter / "frontend"
        shutil.copytree(work / "frontend/src/gen/sdk", frontend / "src/gen/next")
        run("node_modules/.bin/tsc", "--noEmit", "false", "--rootDir", "src", "--outDir", "compiled", cwd=frontend)
        for version, root in (("old", starter), ("new", work)):
            binary = work / version
            run("go", "build", "-mod=readonly", "-o", binary, "./cmd/server", cwd=root / "backend")
            address = port()
            with serve([binary, f"--addr=127.0.0.1:{address}"], root, address):
                run("node", Path(__file__).with_name("compatibility.mjs"), arm, version,
                    f"http://127.0.0.1:{address}", cwd=frontend)
