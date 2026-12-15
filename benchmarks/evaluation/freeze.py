"""Hash the public protocol independently of its Git commit and evidence."""
import json
from schedule import ROOT, canonical, digest

repo = ROOT.parents[1]
files = [p for p in ROOT.rglob("*") if p.is_file() and "__pycache__" not in p.parts]
files += [repo / name for name in (
    "scripts/verify_p1b3a.sh", "examples/fullstack/frontend/package-lock.json",
    "tools/sdkgen/package-lock.json", "docs/adr/ADR-040-p1b3a-independent-evaluation-protocol.md",
    "docs/rfc/v0.1-p1b3a-independent-evaluation-spec.md")]
hashes = {str(p.relative_to(repo)): digest(p.read_bytes()) for p in sorted(files)}
print(json.dumps(dict(sha256=digest(canonical(hashes)), files=hashes), indent=2))
