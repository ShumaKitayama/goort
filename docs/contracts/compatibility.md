# GOort Bidirectional API Compatibility

Compatibility is evaluated independently in two directions:
1. **`oldClientToNewServer`:** Can an existing client continue calling the new server? (`I_old <= I_new`, `O_new <= A_old`)
2. **`newClientToOldServer`:** Can a new client continue calling the old server? (`I_new <= I_old`, `O_old <= A_new`)

## Four Verdict States

| Verdict | Meaning |
|---|---|
| `COMPATIBLE` | Compatible under declared Schema IR and transport assumptions |
| `BREAKING` | Wire/contract incompatibility detected |
| `POTENTIALLY_BREAKING` | May break depending on client strictness (e.g., unknown output fields before P1a SDK, `200 -> 201`) |
| `UNKNOWN` | Insufficient static information (never coerced to `COMPATIBLE`, e.g., `Permission` string changes) |

## Exact `int64` Constraint Evaluation
Integer bounds (`minInt`, `maxInt`) are compared using exact `*int64` values without `float64` conversion, preserving precision beyond $2^{53}$.
