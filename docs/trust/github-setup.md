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

## 2. General adopter onboarding and bootstrap
1. Copy `.github/workflows/goort-gate.yml` and `.github/CODEOWNERS.template` (as `.github/CODEOWNERS` with real `@OWNER_OR_TEAM`).
2. Establish initial baseline on `main` via an explicitly reviewed bootstrap PR (`goort snapshot --write`, `goort check --ratchet --bootstrap`).
3. Configure GitHub Rulesets on `main` requiring `goort-contract-gate` and disabling force-push/deletion.

## 3. Applying to GOort Itself
- GOort stores its own Outer Harness in `tools/internal/gate/`, `scripts/goort-gate.sh`, and `.github/workflows/goort-gate.yml`.
- Any PR touching `.goort/`, `.github/workflows/goort-gate.yml`, or `tools/internal/{agc,contracts,policy,ratchet,gate,cli}/` must be reviewed by trusted maintainers before merging to `main`.
- Proposed GitHub Ruleset configuration for `main` is stored at `docs/trust/github-ruleset-proposal.json` (**Owner判断待ち**: requires Repository Owner approval/application on GitHub before `TrustTier 1` can be achieved in live CI).

## 4. Reference workflow and publisher setup

- GOort checks its root Go module against the tracked policy and snapshot directory. The empty marker retains an explicit zero-operation baseline for the framework's root module. Projects with app entrypoints must commit their reviewed snapshots.
- The reference workflow runs as unverified CI. A protected deployment must run its controller from trusted configuration and use a dedicated GitHub App to publish the required `goort-contract-gate` check. Set `GOORT_GATE_APP_ID` to that approved App ID in the trusted controller and pin it in the Ruleset's `integration_id` (or the branch protection check's `app_id`). Requiring the check name from an unpinned or shared publisher does not establish independent verification.
- When trusted external evidence is required, supply its file with `--evidence` and set `GOORT_EVIDENCE_HMAC_KEY` in the controller to a base64-encoded secret of at least 32 bytes. Keep the key outside candidate jobs. A signer must use the digest of the isolated build context reported by the gate.
- Fork PRs stop with a rejection. Merge Queue evaluation supports a group only when its actual checkout proves a single same-repository PR against the event base. The group commit is the evaluated checkout. Reviews are fetched and validated against that PR's head. Groups with ambiguous membership, unsupported topology or stale metadata stop before evaluation.
- The current protection verifier verifies basic enforcement. The strict profile still requires validation of the additional rules in the table and cannot be declared from basic proof.

## 5. GitHub-Dependent Verification Checklist (Manual)
- [ ] Verify Branch Protection / Ruleset is active on `main`
- [ ] Verify `goort-contract-gate` is required from the dedicated trusted GitHub App
- [ ] Verify non-admin PR author cannot self-approve or bypass
- [ ] Verify admin bypass policy matches intended Enforcement Level
