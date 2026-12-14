# P1b-3a — v4 awaiting independent re-review

Review [#24](https://github.com/ShumaKitayama/goort/issues/24) against RFC v1.1 §13.2. The public implementation commit in evidence-manifest.json fixes protocol, fixture builder, scorer, configuration and sample order. The evidence commit adds the observations and inventory. Use a checkout with the pinned baseline in Git history.

1. Read the proposal and protocol, then compare tasks.json to all three starters. Inspect differences in user documentation, generator coverage, repair effort, public diagnostics and the old client definitions. Determine whether the task difficulty is comparable.
2. Provision the pinned tools and caches described in protocol.md. From the repository root run `python3 -B benchmarks/evaluation/evidence.py`, then `bash scripts/verify_p1b3a.sh`. The latter runs the existing regression suite and public checks. The `public` argument runs only the new checks. Compare file digests against an independently trusted checkout before executing any candidate scripts.
3. Recompute schedule and scorer results. Inspect handling of incomplete and forged records, outage adjudication, paired counts, SLO filtering and optional telemetry. Verify the runner can enforce the model, tool, time, token and session constraints without a live trial. Reject incompatible provisions before dispatch.
4. Assign a custodian independent of implementation. Keep cases, baseline, signing material and runner outside guest reach. Bind only their approved public identifiers in a reviewed amendment. Require actual guest read/write denial and redaction evidence, including negative controls. Do not share private cases with the implementation team.
5. Record the independent Codex verdict and the owner's decision separately. Keep #24 open. No approval, merge or #25 dispatch is implied by these artifacts.

The initial sandbox cache failure and the first SDK manifest failure are retained. Inspect final reruns separately. A public verifier exit of zero covers public checks only. BLOCKED and NOT_RUN rows remain outstanding.

## Changes since 371753e

The v3 review held approval because declared GOort domain errors use title. Version 4 compares Huma detail and GOort title against the explanation declared for the matching status and code. The temporary Huma handler returns a typed StatusError with an embedded ErrorModel and code extension. The GOort handler returns goort.Fail for a declared ErrorSpec. No wire adapter adds message. Review application_errors.py and the six TA-app rows in the matrix. The probes check an authorized application failure rather than an authentication failure, missing route or framework decoder error.

No trials used v3. The starter trees, three Go modules and selector remain unchanged. The public verification log is new. The full regression and selector logs are retained from the initial submission.

## Changes since c068b0c

Independent review held v2 because its lowercase code and message requirements conflicted with standard authentication responses. Version 3 keeps every starter unchanged. It defines one semantic mapping for native 401 and 403 problems. Check auth_errors.py against the operation schemas, two unauthenticated requests and three forbidden requests in each arm. Only GOort declares wire code and type constants, so those must also match. The public tests mutate declarations and observed bodies to exercise rejection paths. The private reviewer must check all applicable candidate routes independently.

No trial used v2. The v3 code and message rule for application errors was superseded by v4. SDK error generation remains outside the criterion. The regression and selector logs are unchanged from the initial submission. No full three-module rerun was made for this protocol-only revision.

## Changes since 4cf2e6e

The initial review held approval. Protocol v2 proposes a common tolerant reader for additive response fields. The previous A/B reader rejected the optional description before any agent work. The generator now preserves extra success fields while checking known values. Request validation is unchanged. The four public list combinations per arm exercise the actual generated SDK and loopback HTTP. The shared demonstration patch is scored under shared_dto. No pilot session used v1.

The T-A typed_errors check covers server declarations and observed HTTP errors. Check the status and code map in tasks.json. Generated SDK error types and decoders are outside that criterion. The five-case Python calibration has a separate result from the three unmeasured gate panels. Withhold FP/FN rates for every gate.

The public digest is a proposed revision. Keep the prior submission and its digest in the manifest. Require independent review and owner acceptance before a final freeze.

## Scope of verification

The regression job started with the three modules unchanged from baseline while the isolated benchmark was being developed. It covers the unchanged three modules and selector. The public-only job ran separately on the submitted benchmark files. Its initial regression NOT_RUN line describes that invocation alone. The two logs are separate. Compare the current digest entries against the implementation commit. Reproduce the combined check on the submission when reviewing.

An internal Neon review found seven issues around evidence binding, regression handling, budgets, missing observations, censoring, incidents and SLO eligibility. A fresh Neon recheck reported those fixes passing all nine Python tests. It did not evaluate hidden cases, approve the submission or substitute for the independent Codex decision.
