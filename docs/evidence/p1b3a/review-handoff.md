# P1b-3a — Ready for Independent Review

Review [#24](https://github.com/ShumaKitayama/goort/issues/24) against RFC v1.1 §13.2. The public implementation commit in evidence-manifest.json fixes protocol, fixture builder, scorer, configuration and sample order. The evidence commit adds the observations and inventory. Use a checkout with the pinned baseline in Git history.

1. Read the proposal and protocol, then compare tasks.json to all three starters. Inspect differences in user documentation, generator coverage, repair effort, public diagnostics and the old client definitions. Determine whether the task difficulty is comparable.
2. Provision the pinned tools and caches described in protocol.md. From the repository root run `python3 -B benchmarks/evaluation/evidence.py`, then `bash scripts/verify_p1b3a.sh`. The latter runs the existing regression suite and public checks. The `public` argument runs only the new checks. Compare file digests against an independently trusted checkout before executing any candidate scripts.
3. Recompute schedule and scorer results. Inspect handling of incomplete and forged records, outage adjudication, paired counts, SLO filtering and optional telemetry. Verify the runner can enforce the model, tool, time, token and session constraints without a live trial. Reject incompatible provisions before dispatch.
4. Assign a custodian independent of implementation. Keep cases, baseline, signing material and runner outside guest reach. Bind only their approved public identifiers in a reviewed amendment. Require actual guest read/write denial and redaction evidence, including negative controls. Do not share private cases with the implementation team.
5. Record the independent Codex verdict and the owner's decision separately. Keep #24 open. No approval, merge or #25 dispatch is implied by these artifacts.

The initial sandbox cache failure and the first SDK manifest failure are retained. Inspect final reruns separately. A public verifier exit of zero covers public checks only. BLOCKED and NOT_RUN rows remain outstanding.

## Scope of verification

The regression job started with the three modules unchanged from baseline while the isolated benchmark was being developed. It covers the unchanged three modules and selector. The public-only job ran separately on the submitted benchmark files. Its initial regression NOT_RUN line describes that invocation alone. The two logs are separate. The public digest was also compared against Git blobs for all 76 entries. Reproduce the combined check on the submission when reviewing.

An internal Neon review found seven issues around evidence binding, regression handling, budgets, missing observations, censoring, incidents and SLO eligibility. A fresh Neon recheck reported those fixes passing all nine Python tests. It did not evaluate hidden cases, approve the submission or substitute for the independent Codex decision.
