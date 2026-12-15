"""Run the named public checks and emit machine-readable synthetic outcomes."""
import json
import sys
import unittest

from aggregate import aggregate
from scorer import require
from test_protocol import KEY, Protocol, example, score, seal

names = {"test_regressions_and_budget", "test_archive", "test_aggregation", "test_all_invariants", "test_authenticated_transport",
         "test_forgery", "test_mutants", "test_schedule", "test_wrong_binding_or_incomplete"}
suite = unittest.defaultTestLoader.loadTestsFromTestCase(Protocol)
require({t.id().split(".")[-1] for t in suite} == names)
result = unittest.TextTestRunner(stream=sys.stderr, verbosity=2).run(suite)
require(result.wasSuccessful() and result.testsRun == len(names) and not result.skipped
        and not result.expectedFailures)
r = example()
cases = {"success": r, "partial": r | {"checks": r["checks"] | {"tenant": False}},
         "failed": r | {"checks": dict.fromkeys(r["checks"], False)},
         "not_run": example(status="not_run")}
records = [seal(example(f"T-B-{i}-A", status)) for i, status in enumerate(
    ["completed", "timeout", "provisioning", "refusal"], 1)]
print(json.dumps(dict(synthetic=True, passed=sorted(names),
                      outcomes={k: score(v) for k, v in cases.items()},
                      sample_cell=aggregate(records, KEY, synthetic=True)["cells"]["T-B/A"]), indent=2))
