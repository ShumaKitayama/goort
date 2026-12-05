# GOort Policy Format (`goort.policy/v1`)

Built-in conservative Default Policy (`--policy=builtin`) requires no file. An optional `.goort/policy.json` may customize approved permissions, explicit compatibility assumptions, or tighten rules.

```json
{
  "policySchemaVersion": "goort.policy/v1",
  "ruleSetVersion": "goort.ratchet.rules/v1",
  "profile": "conservative-default",
  "approvedPermissions": [
    {
      "entrypointId": "public-api",
      "permission": "orders:create",
      "accessLevel": "tenant"
    }
  ],
  "compatibilityAssumptions": {
    "allowUnknownOutputFields": false
  },
  "ruleOverrides": {
    "GOORT-RATCHET-REL-002": "BLOCK"
  }
}
```

## Safety Floors & Strict Parsing
- Rejects symlinks, duplicate JSON keys, unknown members, unknown `ruleId`s, and invalid UTF-8.
- Built-in `BLOCK` / `INVALID` safety-floor rules (`safetyFloor: true`) cannot be downgraded to `REVIEW` or `INFO`.
- **Trust Boundary:** A local `.goort/policy.json` in an untrusted workspace is not independently trusted (`trustTier: 0`) until P0d-3 Outer Harness enforcement.
