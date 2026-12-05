# GOort Independent Outer Harness Threat Model

## 1. Actors & Untrusted Inputs
- **Actor (Untrusted Proposer):** AI coding agents or human developers submitting PRs / candidate commits.
- **Untrusted Artifacts:** Candidate Go source code, Candidate `.goort/contracts/`, Candidate `.goort/policy.json`, Candidate `scripts/`, Candidate `.github/workflows/`, Candidate test exit codes/JSON reports, and Candidate-supplied build flags (`GOPACKAGESDRIVER`, `GOFLAGS`, `toolexec`, `replace`).

## 2. Trusted Authority
- **Protected Target Branch (`main`):** Stores the Approved Baseline (`.goort/contracts/`), Protected Policy (`.goort/policy.json`), and Trusted Verifier source.
- **Outer Controller (CI Workflow / Trusted Runner):** Checks out the protected Base separately, builds the Trusted Verifier from Base, and constructs `ProtectedContext` from platform-verified metadata.
- **Human Reviewers & Privileged Approvers:** Identified by stable numeric GitHub User IDs with verified repository permissions (`write`+ for `REVIEW`, `policy.privilegedApprovers` for `BLOCK`). Self-approval by the PR author is strictly forbidden.

## 3. Trust Tiers & Enforcement Levels
- **Trust Tier 0 (`LOCAL_SIMULATION` / `CI_UNVERIFIED_PROTECTION`):** Local developer runs or CI runs where GitHub Rulesets/Branch Protection have not been verified. Useful for deterministic feedback, never sufficient for independent merge assurance.
- **Trust Tier 1 (`CI_PROTECTED_BASIC` / `CI_PROTECTED_STRICT`):** Protected CI with enforced GitHub Rulesets/Branch Protection, required status checks, CODEOWNERS, and non-bypassable verifier/baseline/policy protection.
- **Trust Tier 2 (Future / Out of Scope for P0d-3):** Cryptographic attestation (Sigstore/Cosign/in-toto) and dedicated external GitHub App.

## 4. Explicit Out-of-Scope Guarantees
- Shared GitHub credentials between AI and human accounts cannot be distinguished automatically by GitHub API alone.
- `GOPROXY=off` does not provide OS-level network isolation; OS/container network isolation is required in hardened runners.
- GitHub administrator bypass is a GitHub repository governance concern outside local verifier code.
