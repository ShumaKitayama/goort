"""Audit actual guest exports. This is not a guest isolation test."""
import json
import subprocess
import sys
import tempfile
from pathlib import Path

from materialize import inventory
from schedule import CONFIG, ROOT, TASKS
from scorer import require

pins = json.loads((ROOT / "fixtures.json").read_bytes())
with tempfile.TemporaryDirectory() as tmp:
    for arm in CONFIG["arms"]:
        for task, detail in TASKS.items():
            dest = Path(tmp) / (arm + task)
            subprocess.run([sys.executable, "-B", ROOT / "materialize.py", "--export", arm,
                            "--task", task, "--dest", dest], check=True)
            prompt = dest / "TASK.txt"
            require(prompt.read_text() == detail["prompt"] + "\n")
            prompt.unlink()
            require(inventory(dest) == pins[arm])
            print(f"allowlisted starter and single prompt {arm}/{task} OK")
    test = Path(tmp) / "link"
    test.symlink_to(ROOT / "config.json")
    try:
        inventory(Path(tmp))
    except ValueError:
        print("symlink rejected")
    else:
        raise ValueError("accepted link")
