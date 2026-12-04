# GOort JSON Protocol (`protocolVersion: "0.1"`)

All machine-readable commands (`--format=json` / `--json`) emit a single deterministic JSON object to `stdout` with zero ANSI escape codes or human log lines. Human diagnostics and errors go to `stderr`.

---

## 1. Envelope Schema

```json
{
  "protocolVersion": "0.1",
  "command": "check",
  "status": "PASS",
  "exitCode": 0,
  "scope": {
    "kind": "static_analysis",
    "entrypoints": ["admin-api", "public-api"]
  },
  "verification": {
    "staticAnalysis": "PASS",
    "runtimeRegistryParity": "NOT_RUN",
    "businessAuthorization": "UNKNOWN"
  },
  "diagnostics": [],
  "execution": {
    "loader_name": "NoChangeFastPath",
    "cache_mode": "incremental",
    "fast_path_hit": true,
    "packages_total": 12,
    "packages_reused": 12,
    "cache_hits": 12,
    "cache_misses": 0,
    "cache_bytes": 139076,
    "retries": 0,
    "phases": {
      "build_context_resolve_ms": 0.4,
      "input_discovery_ms": 0.5,
      "cache_lookup_ms": 0.6,
      "load_parse_typecheck_ms": 0,
      "extract_summary_ms": 0,
      "rule_eval_ms": 0,
      "graph_aggregate_ms": 0,
      "cache_write_ms": 0,
      "total_ms": 1.6
    }
  }
}
```

### Status Values
- `PASS`: Static checks succeeded with no `ERROR` diagnostics.
- `VIOLATED`: One or more `ERROR` diagnostics detected (`exitCode: 1`).
- `INCOMPLETE`: Target/operation missing or ambiguous (`exitCode: 1`).
- `ERROR`: Argument, load, or timeout error (`exitCode: 2`).
- `CANCELLED`: Interrupted by signal (`exitCode: 130`).

---

## 2. Structured Diagnostics

Each item in `diagnostics` includes:
- `ruleId`, `severity` (`ERROR|WARN|INFO`), `axis` (`structure|security|privacy|reliability`)
- `entrypointId`, `operationId` (omitted when not applicable)
- `verdict` (`SATISFIED|VIOLATED|UNKNOWN`)
- `evidence` (`kind`: `STATIC|RUNTIME|TEST`, `enforcement`: `ENFORCED|NOT_ENFORCED|UNKNOWN`, `coverage`)
- `sourceLocation` (`file` relative to workspace root with `/`, `line`, `column`)
- `message`, `remediation`, `nextAction` (`FIX|ESCALATE_TO_HUMAN|RETRY_ENVIRONMENT|NONE`)

---

## 3. Graph & Impact Payloads

- `goort graph --format=json` returns `data` as a `GraphPage` containing `projection`, `totalCount`, `returnedCount`, `omittedCount`, `truncated`, `nextHint`, and the requested `contract` / `structure` / `evidence` / `operation` view.
- `goort impact --format=json` returns `data` as an `ImpactResult` containing `target`, `affectedOperations`, `affectedPackages`, `unknownBoundaries`, and `complete: false`.
