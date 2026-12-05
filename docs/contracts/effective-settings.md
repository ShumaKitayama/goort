# GOort Canonical Effective SRE Settings Specification (v0.1-P0e-1)

Both Runtime (`goort.New`) and Static Analysis (AGC) share `internal/schema.ResolveEffectiveLimits` (`internal/schema/sre.go`):
- **Negative values:** Rejected by `goort.New` and flagged with `ERROR` diagnostic (`GOORT-AGC-001`) by AGC.
- **Zero / Omitted values:** Resolve to defaults (`GlobalConcurrency=48`, `ReadConcurrency=32`, `WriteConcurrency=16`, `Deadline=5s (Read) / 10s (Write)`, `MaxBodyBytes=0 (GET/HEAD) / 1MiB (Write)`, `MaxResponseBytes=4MiB`).
- **`MaxConcurrency` precedence:** Overrides both `MaxReadConcurrency` and `MaxWriteConcurrency`.
- **`GET`/`HEAD` body limit:** Always `0` regardless of `Options.MaxBodyBytes` or Profile.
- **Nanosecond Precision:** `DeadlineNs` preserves exact `time.Duration` nanoseconds identically across Runtime (`RegistryLimits.DeadlineNs`) and AGC (`LimitsContract.DeadlineNs`), preventing sub-millisecond truncation (`500µs`, `1500µs`).
- **Dynamic expressions in AGC:** Represented as `nil` (UNKNOWN); Parity returns `StatusUnknown` (never `StatusMatch`) when any required SRE setting is `nil`.
- **Static CSRF Origins:** AGC validates every static origin using `net/http.CrossOriginProtection.AddTrustedOrigin` (A15).
