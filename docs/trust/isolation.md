# GOort Build & Execution Isolation Model

## 1. Whitelisted Child Environment
When analyzing or executing Candidate Go code, `BuildIsolatedEnv` constructs a clean environment from scratch (never inheriting `GITHUB_TOKEN`, `GH_TOKEN`, `GOPACKAGESDRIVER`, or arbitrary `GOFLAGS`):
- `GOPACKAGESDRIVER=off`
- `GOFLAGS=`
- `GOENV=off`
- `GOTOOLCHAIN=local`
- `CGO_ENABLED=0`
- `GOWORK=off`
- `GOPROXY=off`
- Separate `GOPATH`, `HOME`, and `TMPDIR`, with cache directories supplied by the controller

## 2. Rejected Candidate Build Directives
- `-toolexec`, `-overlay`, `-modfile`, `-mod=vendor` in `buildContext.buildFlags` are rejected.
- `go.mod` `replace` directives pointing outside the Candidate directory (`../` or absolute paths escaping `candidateDir`) are rejected by `CheckCandidateGoMod`.
- Symlinked files inside Candidate tree, Protected Context, Protected Policy, or Review fixtures are rejected.

## 3. Filesystem & Tree Integrity
- `ComputeTreeDigest` hashes all Candidate regular files before and after Fresh AGC (`NoCache: true`) to detect mid-analysis mutation.
- Protected Baseline, Protected Policy, Protected Context, and Verification Report outputs must reside outside the Candidate write boundary.

## 4. Local Simulation vs OS/Container Isolation
- `GOPROXY=off` disables Go module proxy fetching, **not** OS-level network syscalls.
- The reference Linux workflow routes candidate Go subprocesses through Bubblewrap. It binds the checkout and module cache read-only, creates a private network namespace, and exposes only its configured temporary directories and build cache as writable. The wrapper exits on a sandbox setup failure.
- Apply resource limits and protect the controller itself in the runner. Local simulations still report `LOCAL_SIMULATION` (`TrustTier: 0`).
