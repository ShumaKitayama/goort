# GOort GitHub Enforcement Setup Guide

## 1. Basic vs Strict Configuration
| Setting | `CI_PROTECTED_BASIC` | `CI_PROTECTED_STRICT` |
|---|---|---|
| Branch Protection / Ruleset on `main` | Enabled | Enabled |
| Require PR before merging | Yes | Yes |
| Require `goort-contract-gate` status check | Yes | Yes + Require branches up-to-date |
| Dismiss stale PR approvals on new commits | Recommended | Required |
| Require review from Code Owners (`.github/CODEOWNERS`) | Recommended | Required |
| Restrict who can push / force-push / delete `main` | Required | Required (no admin bypass) |
| Merge Queue (`merge_group`) | Optional | Recommended |

## 2. General Adopter Onboarding & Bootstrap
1. Copy `.github/workflows/goort-gate.yml` and `.github/CODEOWNERS.template` (as `.github/CODEOWNERS` with real `@OWNER_OR_TEAM`).
2. Establish initial baseline on `main` via an explicitly reviewed bootstrap PR (`goort snapshot --write`, `goort check --ratchet --bootstrap`).
3. Configure GitHub Rulesets on `main` requiring `goort-contract-gate` and disabling force-push/deletion.

## 3. Applying to GOort Itself
- GOort stores its own Outer Harness in `tools/internal/gate/`, `scripts/goort-gate.sh`, and `.github/workflows/goort-gate.yml`.
- Any PR touching `.goort/`, `.github/workflows/goort-gate.yml`, or `tools/internal/{agc,contracts,policy,ratchet,gate,cli}/` must be reviewed by trusted maintainers before merging to `main`.
- Proposed GitHub Ruleset configuration for `main` is stored at `docs/trust/github-ruleset-proposal.json` (**Owner判断待ち**: requires Repository Owner approval/application on GitHub before `TrustTier 1` can be achieved in live CI).

## 4. Fork PR & Merge Queue Limitations
- **Fork PRs:** `.github/workflows/goort-gate.yml` fails closed (exits non-zero) on fork PRs rather than skipping with `Success` or using `pull_request_target` on untrusted candidate code.
- **Merge Queue:** `merge_group` resolves the associated PR via `/repos/{owner}/{repo}/commits/{sha}/pulls` and fails closed if no PR can be resolved; GitHub Rulesets must enforce `goort-contract-gate` on merge groups to prevent stale check reuse.

## 5. GitHub-Dependent Verification Checklist (Manual)
- [ ] Verify Branch Protection / Ruleset is active on `main`
- [ ] Verify `goort-contract-gate` is listed as a Required Status Check
- [ ] Verify non-admin PR author cannot self-approve or bypass
- [ ] Verify admin bypass policy matches intended Enforcement Level
