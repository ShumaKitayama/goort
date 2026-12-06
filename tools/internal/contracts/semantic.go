package contracts

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/ShumaKitayama/goort/internal/schema"
	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

// ValidateAppSemantics verifies that a syntactically valid AppSnapshot is semantically valid.
func ValidateAppSemantics(ep agc.ContractEntrypoint) error {
	if err := ValidateAppID(ep.EntrypointID); err != nil {
		return err
	}
	if ep.GlobalConcurrency != nil && *ep.GlobalConcurrency <= 0 {
		return fmt.Errorf("app %q: globalConcurrency must be > 0, got %d", ep.EntrypointID, *ep.GlobalConcurrency)
	}
	if strings.TrimSpace(ep.CSRFContract.Mechanism) == "" {
		return fmt.Errorf("app %q: csrfContract.mechanism must not be empty", ep.EntrypointID)
	}
	return nil
}

// ValidateOperationSemantics verifies that an OperationSnapshot satisfies GOort contract invariants.
func ValidateOperationSemantics(op agc.ContractOperation) error {
	if err := ValidateAppID(op.EntrypointID); err != nil {
		return err
	}
	if err := ValidateOperationID(op.OperationID); err != nil {
		return err
	}
	switch op.Method {
	case http.MethodGet, http.MethodHead, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
	default:
		return fmt.Errorf("operation %s/%s: invalid HTTP method %q", op.EntrypointID, op.OperationID, op.Method)
	}
	if !strings.HasPrefix(op.RoutePattern, "/") {
		return fmt.Errorf("operation %s/%s: routePattern %q must start with '/'", op.EntrypointID, op.OperationID, op.RoutePattern)
	}
	if op.SuccessStatus < 200 || op.SuccessStatus > 299 {
		return fmt.Errorf("operation %s/%s: successStatus %d must be 2xx", op.EntrypointID, op.OperationID, op.SuccessStatus)
	}
	if op.SuccessStatus == http.StatusNoContent && len(op.OutputSchema) > 0 {
		return fmt.Errorf("operation %s/%s: 204 No Content must not define outputSchema fields", op.EntrypointID, op.OperationID)
	}
	switch op.Access.Level {
	case "public", "auth":
	case "tenant":
		if strings.TrimSpace(op.Access.Permission) == "" {
			return fmt.Errorf("operation %s/%s: access.level %q requires non-empty permission", op.EntrypointID, op.OperationID, op.Access.Level)
		}
	default:
		return fmt.Errorf("operation %s/%s: invalid access.level %q", op.EntrypointID, op.OperationID, op.Access.Level)
	}

	lim := op.Reliability.EffectiveLimits
	if lim.DeadlineNs != nil {
		if *lim.DeadlineNs <= 0 {
			return fmt.Errorf("operation %s/%s: deadlineNs must be > 0, got %d", op.EntrypointID, op.OperationID, *lim.DeadlineNs)
		}
	} else if lim.DeadlineMs != nil && *lim.DeadlineMs <= 0 {
		return fmt.Errorf("operation %s/%s: deadlineMs must be > 0, got %d", op.EntrypointID, op.OperationID, *lim.DeadlineMs)
	}
	if lim.MaxBodyBytes != nil && *lim.MaxBodyBytes < 0 {
		return fmt.Errorf("operation %s/%s: maxBodyBytes must be >= 0, got %d", op.EntrypointID, op.OperationID, *lim.MaxBodyBytes)
	}
	if lim.MaxResponseBytes != nil && *lim.MaxResponseBytes <= 0 {
		return fmt.Errorf("operation %s/%s: maxResponseBytes must be > 0, got %d", op.EntrypointID, op.OperationID, *lim.MaxResponseBytes)
	}
	if lim.MaxProfileConcurrency != nil && *lim.MaxProfileConcurrency <= 0 {
		return fmt.Errorf("operation %s/%s: maxProfileConcurrency must be > 0, got %d", op.EntrypointID, op.OperationID, *lim.MaxProfileConcurrency)
	}
	if lim.MaxGlobalConcurrency != nil && *lim.MaxGlobalConcurrency <= 0 {
		return fmt.Errorf("operation %s/%s: maxGlobalConcurrency must be > 0, got %d", op.EntrypointID, op.OperationID, *lim.MaxGlobalConcurrency)
	}

	for _, es := range op.ErrorSpecs {
		if strings.TrimSpace(es.Code) == "" {
			return fmt.Errorf("operation %s/%s: errorSpec code must not be empty", op.EntrypointID, op.OperationID)
		}
		if es.Status < 400 || es.Status > 599 {
			return fmt.Errorf("operation %s/%s: errorSpec %q status %d must be 4xx/5xx", op.EntrypointID, op.OperationID, es.Code, es.Status)
		}
	}

	for _, f := range op.InputSchema.Path {
		if err := validateFieldSemantics(op, "input.path", false, false, f); err != nil {
			return err
		}
	}
	for _, f := range op.InputSchema.Query {
		if err := validateFieldSemantics(op, "input.query", false, false, f); err != nil {
			return err
		}
	}
	for _, f := range op.InputSchema.Headers {
		if err := validateFieldSemantics(op, "input.headers", false, false, f); err != nil {
			return err
		}
	}
	for _, f := range op.InputSchema.Body {
		if err := validateFieldSemantics(op, "input.body", true, false, f); err != nil {
			return err
		}
	}
	for _, f := range op.OutputSchema {
		if err := validateFieldSemantics(op, "output", false, true, f); err != nil {
			return err
		}
	}
	return nil
}

func validateFieldSemantics(op agc.ContractOperation, section string, allowSensitive, isOutput bool, f schema.FieldSchema) error {
	if strings.TrimSpace(f.Name) == "" {
		return fmt.Errorf("operation %s/%s: %s field has empty name", op.EntrypointID, op.OperationID, section)
	}
	isSens := f.Privacy == schema.PrivacySensitive || f.WireFormat == schema.WireSensitiveString
	if isSens && !allowSensitive {
		kind := "non-body input"
		if isOutput {
			kind = "output DTO"
		}
		return fmt.Errorf("operation %s/%s: Sensitive field %s.%s forbidden in %s", op.EntrypointID, op.OperationID, section, f.Name, kind)
	}
	c := f.Constraints
	if c.MinInt != nil && c.MaxInt != nil && *c.MinInt > *c.MaxInt {
		return fmt.Errorf("operation %s/%s: %s.%s minInt (%d) > maxInt (%d)", op.EntrypointID, op.OperationID, section, f.Name, *c.MinInt, *c.MaxInt)
	}
	if c.MinFloat != nil && c.MaxFloat != nil && *c.MinFloat > *c.MaxFloat {
		return fmt.Errorf("operation %s/%s: %s.%s minFloat > maxFloat", op.EntrypointID, op.OperationID, section, f.Name)
	}
	if c.MinLen != nil && *c.MinLen < 0 {
		return fmt.Errorf("operation %s/%s: %s.%s minLen < 0", op.EntrypointID, op.OperationID, section, f.Name)
	}
	if c.MaxLen != nil && *c.MaxLen < 0 {
		return fmt.Errorf("operation %s/%s: %s.%s maxLen < 0", op.EntrypointID, op.OperationID, section, f.Name)
	}
	if c.MinLen != nil && c.MaxLen != nil && *c.MinLen > *c.MaxLen {
		return fmt.Errorf("operation %s/%s: %s.%s minLen (%d) > maxLen (%d)", op.EntrypointID, op.OperationID, section, f.Name, *c.MinLen, *c.MaxLen)
	}
	for _, ch := range f.Children {
		if err := validateFieldSemantics(op, section+"."+f.Name, allowSensitive, isOutput, ch); err != nil {
			return err
		}
	}
	if f.Element != nil {
		el := *f.Element
		if el.Name == "" {
			// Slice elements are anonymous by construction; only named fields must be non-empty.
			el.Name = "[]"
		}
		if err := validateFieldSemantics(op, section+"."+f.Name+"[]", allowSensitive, isOutput, el); err != nil {
			return err
		}
	}
	return nil
}
