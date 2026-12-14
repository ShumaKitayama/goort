"""Order and identifiers for the public pilot. No model invocation."""
import hashlib
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent
CONFIG = json.loads((ROOT / "config.json").read_bytes())
TASKS = json.loads((ROOT / "tasks.json").read_bytes())


def digest(data):
    return hashlib.sha256(data).hexdigest()


def canonical(obj):
    return json.dumps(obj, sort_keys=True, separators=(",", ":"), allow_nan=False).encode()


def schedule(seed=CONFIG["seed"]):
    def rank(label):
        return digest(f"{seed}/{label}".encode())

    arms = sorted(CONFIG["arms"], key=rank)
    blocks = [(task, repeat) for task in TASKS for repeat in range(CONFIG["repeats"])]
    for task, repeat in sorted(blocks, key=lambda b: rank(f"{b[0]}/{b[1]}")):
        offset = (repeat + sorted(TASKS, key=rank).index(task)) % len(arms)
        for arm in arms[offset:] + arms[:offset]:
            yield dict(id=f"{task}-{repeat+1}-{arm}", task=task, arm=arm,
                       block=repeat+1, seed=seed)


if __name__ == "__main__":
    print(json.dumps(list(schedule()), indent=2))
