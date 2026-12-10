# P1b-2a verification scope

- Browser coverage uses Chrome 158.0.8127.109 on arm64 macOS. Linux,
  Windows, Firefox, Safari, and other Chrome versions are NOT_RUN.
- The standalone example uses fixture credentials, an in-memory store,
  and a local HTTP cookie without the Secure attribute. Use loopback and
  isolated browser profiles for fixture sessions.
- The hostile Origin and cross-site Fetch Metadata cases use real HTTP
  through the proxy to observe server-side rejection. Browser cookie
  behavior is exercised separately through a same-origin mutation.
- Local Fast and configured Full operate at Trust Tier 0. Stages marked
  NOT_APPLICABLE supply no acceptance evidence. The browser and proxy
  results come from the separate browser suite.
- Fresh onboarding reported npm advisories for the existing locked
  generator toolchain. The example retains that generator and its integrity
  checks. The separate frontend lockfile was updated to Vite 6.4.6.
- The smoke benchmarks use the existing runtime and verifier fixtures on one
  machine and preserve the existing Fast budgets. They establish no broader
  performance result.
- Independent Codex review and project owner acceptance are pending.
