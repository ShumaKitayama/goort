# GOort Trusted Verifier Updates & Bootstrap

## 1. Verifier Update Lifecycle
1. The Outer Harness always builds the Trusted Verifier from the **Protected Base** (`main`), never from the Candidate PR branch.
2. When a PR modifies `tools/internal/gate/`, `tools/internal/policy/`, `tools/internal/contracts/`, or `tools/internal/agc/`:
   - The current Base verifier evaluates the PR.
   - Because `CODEOWNERS` protects these directories, trusted maintainer review is required before merge.
   - Once merged into `main`, subsequent PRs automatically use the updated Base verifier (`VerifierIdentity.Commit` and `BinaryDigest` update accordingly).

## 2. Initial Trust Anchor & Bootstrap
- Establishing the initial Trust Anchor requires human Project Owner verification of:
  1. The baseline commit SHA on `main`.
  2. The initial `.goort/contracts/` snapshot and `.goort/policy.json`.
  3. GitHub Ruleset / Branch Protection settings.
- Once any baseline `.json` file exists in `baseContractsDir`, `EvaluateLocalRatchet` and `EvaluateGate` strictly refuse `--bootstrap` / `allowBootstrap: true` so a Candidate cannot reset the baseline.
