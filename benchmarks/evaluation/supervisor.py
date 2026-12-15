"""Trusted host only. The private archive never enters the agent filesystem."""
import argparse
import subprocess
from pathlib import Path

from schedule import canonical, digest
from scorer import bindings, evaluate, require, run_oracle, signature, strict_json


def attest(archive, executable, key, *, synthetic=False):
    """Read runner-owned inputs. No candidate-provided paths or command execution."""
    meta = strict_json((archive / "session.json").read_bytes())
    require(type(meta) is dict and set(meta) == {"id", "status", "start", "end", "metrics", "exits"})
    record = bindings(meta["id"], synthetic)
    require(canonical(record) == canonical(strict_json((archive / "assignment.json").read_bytes())))
    exits = meta.pop("exits")
    require(type(exits) is list)
    require({p.name for p in archive.glob("command-*")} == {f"command-{i}" for i in range(len(exits))})
    commands = [dict(command_sha256=digest((archive / f"command-{i}").read_bytes()), exit=code)
                for i, code in enumerate(exits)]
    if meta["status"] == "completed":
        try:
            report = run_oracle(executable, meta["id"], synthetic=synthetic)
        except (subprocess.SubprocessError, OSError, ValueError) as error:
            # An incident is retained for adjudication, never automatically excluded.
            incident = dict(id=meta["id"], error=type(error).__name__,
                            exit=getattr(error, "returncode", None))
            with (archive / "oracle-incident.json").open("xb") as output:
                output.write(canonical(incident))
            raise ValueError("review required for retained oracle incident") from None
        commands.append(dict(command_sha256=digest(canonical([record["oracle"]["sha256"], meta["id"]])),
                             exit=0))
    else:
        from schedule import CONFIG
        report = dict(id=meta["id"], checks={}, regressions=dict.fromkeys(CONFIG["regressions"]))
    artifacts = dict(transcript=digest((archive / "transcript").read_bytes()),
                     report=digest(canonical(report)))
    record.update(meta, **report, patch=digest((archive / "patch").read_bytes()),
                  commands=commands, artifacts=artifacts)
    envelope = canonical(dict(record=record, mac=signature(record, key)))
    evaluate(envelope, key, synthetic=synthetic)
    return envelope


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    for name in ("archive", "oracle", "key"):
        parser.add_argument(name, type=Path)
    args = parser.parse_args()
    print(attest(args.archive, args.oracle, args.key.read_bytes()).decode())
