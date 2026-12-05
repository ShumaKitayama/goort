# GOort Contract Ratchet (`v0.1-P0d-2`)

`goort check --ratchet --base=<baseline-contracts-dir>` performs local **Trust Tier 0** three-way reconciliation:

1. **Baseline Snapshot:** Strictly loaded and semantically validated from `--base` (or explicit `--bootstrap` mode, which always requires `REVIEW`).
2. **Fresh AGC:** Regenerates candidate contracts directly from Go source (`NoCache: true`) over the full workspace scope (partial `--entrypoint` / package filters are rejected).
3. **Candidate Snapshot:** Strictly loaded from `.goort/contracts` (or `--candidate`) and verified to match the Fresh AGC `AggregateDigest`. Mismatches fail with `INVALID`.
4. **4-Axis Policy Evaluation:** Evaluates every `ChangeEvent` and `RenameCandidate` across **Security**, **Compatibility**, **Privacy**, and **Reliability**.

## Aggregation Priority & Exit Codes

```text
INVALID > BLOCK > REVIEW > PASS
```

| Exit Code | `goort check --ratchet` Meaning |
|---:|---|
| `0` | `validity == VALID` and `decision == PASS` |
| `1` | `INVALID`, `BLOCK`, or `REVIEW` (unapproved requirements) |
| `2` | Invalid arguments, missing `--base` (without `--bootstrap`), or Go load error |
| `130` | Cancelled (`SIGINT`/`SIGTERM`) |

> [!NOTE]
> In P0d-2 (`TrustTier: 0`), `baselineAuthenticityVerified` and `verifierIndependenceVerified` are explicitly `false`. Approval verification and protected CI enforcement belong to P0d-3.
