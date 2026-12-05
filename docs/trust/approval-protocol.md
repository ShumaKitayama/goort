# GOort Approval Protocol

## 1. Canonical Approval Subject (17 Fields)
`ApprovalSubjectDigest` (`sha256:<64 hex>`) binds a length-prefixed SHA-256 over all 17 fields:
1. `schemaVersion` (`goort.approval.subject/v1`)
2. `repositoryIdentity` (`owner/name`)
3. `repositoryNumericId`
4. `pullRequestIdentity` (`pr#<number>`)
5. `targetBranch`
6. `approvedBaseCommit`
7. `candidateHeadCommit`
8. `evaluatedCandidateTreeDigest`
9. `baselineAggregateDigest`
10. `candidateAggregateDigest`
11. `changeSetDigest`
12. `policyDigest`
13. `buildContextDigest`
14. `trustedVerifierIdentity`
15. `evalSemanticsVersion`
16. `requiredVerificationSetDigest`
17. `approvalRequirements` (sorted, deduplicated canonical requirement IDs)

## 2. Structured Review Block Grammar
Both `REVIEW` and `BLOCK` approvals must appear in a GitHub PR Review (`state == APPROVED`) on the exact `candidateHeadCommit` with a structured block:

```yaml
GOORT-APPROVAL:
  subjectDigest: sha256:<64-hex-chars>
  requirements: [req-0001, req-0002]
  reason: Approved contract migration for planned v1.2 release.
```

- **Strict parsing:** Duplicate `GOORT-APPROVAL:` blocks, duplicate keys, unknown keys, malformed digests, and empty requirement lists are rejected. Bare digests in prose are ignored.
- **REVIEW:** Requires `User` reviewer with `write`/`maintain`/`admin` permission, `reviewerId != pullRequestAuthorId`.
- **BLOCK:** Additionally requires `reviewerId` in `policy.privilegedApprovers` and a non-empty, non-whitespace `reason`.
- **INVALID:** Cannot be overridden by any approval.

## 3. Automatic Invalidation Rules
Any change to ANY of the 17 bound fields—including **Base Commit** changes even when `baselineAggregateDigest` is unchanged—changes `ApprovalSubjectDigest` and immediately invalidates prior approvals. `DISMISSED` or `CHANGES_REQUESTED` reviews from the same reviewer revoke their prior `APPROVED` state, and loss of current collaborator permission invalidates approval.
