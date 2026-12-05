package goort

import (
	"bytes"
	"slices"
	"strings"

	"github.com/goort-dev/goort/internal/schema"
)

// RegistrySnapshot is a defensive, read-only snapshot of the effective routes
// and security/SRE contracts actually registered on an App's ServeMux.
// It never exposes handler function pointers, auth providers, or secrets.
type RegistrySnapshot struct {
	AppID             string               `json:"appId"`
	GlobalConcurrency int                  `json:"globalConcurrency"`
	CSRF              RegistryCSRFContract `json:"csrf"`
	Operations        []RegistryOperation  `json:"operations"`
}

// RegistryCSRFContract describes the effective CSRF protection configuration.
type RegistryCSRFContract struct {
	Mechanism      string   `json:"mechanism"`
	TrustedOrigins []string `json:"trustedOrigins"`
	BypassPatterns []string `json:"bypassPatterns"`
	Preconditions  []string `json:"preconditions"`
	Scope          string   `json:"scope"`
}

// RegistryOperation describes the effective contract of a single registered route.
type RegistryOperation struct {
	ID                   string           `json:"id"`
	Method               string           `json:"method"`
	RoutePattern         string           `json:"routePattern"`
	SuccessStatus        int              `json:"successStatus"`
	Access               RegistryAccess   `json:"access"`
	Profile              string           `json:"profile"`
	EffectiveLimits      RegistryLimits   `json:"effectiveLimits"`
	ErrorSpecs           []ErrorSpec      `json:"errorSpecs"`
	SensitiveInputFields []string         `json:"sensitiveInputFields"`
	InputSchemaJSON      []byte           `json:"inputSchemaJson"`
	OutputSchemaJSON     []byte           `json:"outputSchemaJson"`
}

// RegistryAccess describes the effective authorization level and permission.
type RegistryAccess struct {
	Level      string `json:"level"`
	Permission string `json:"permission,omitzero"`
}

// RegistryLimits describes the effective SRE runtime limits for an operation.
type RegistryLimits struct {
	DeadlineMs            int64 `json:"deadlineMs"`
	DeadlineNs            int64 `json:"deadlineNs,omitzero"`
	MaxBodyBytes          int64 `json:"maxBodyBytes"`
	MaxResponseBytes      int64 `json:"maxResponseBytes"`
	MaxProfileConcurrency int   `json:"maxProfileConcurrency"`
	MaxGlobalConcurrency  int   `json:"maxGlobalConcurrency"`
}

// InspectRegistry returns a defensive deep copy of the App's registered contracts.
func (a *App) InspectRegistry() RegistrySnapshot {
	return cloneRegistrySnapshot(a.registry)
}

func cloneRegistrySnapshot(src RegistrySnapshot) RegistrySnapshot {
	dst := RegistrySnapshot{
		AppID:             src.AppID,
		GlobalConcurrency: src.GlobalConcurrency,
		CSRF: RegistryCSRFContract{
			Mechanism:      src.CSRF.Mechanism,
			TrustedOrigins: slices.Clone(src.CSRF.TrustedOrigins),
			BypassPatterns: slices.Clone(src.CSRF.BypassPatterns),
			Preconditions:  slices.Clone(src.CSRF.Preconditions),
			Scope:          src.CSRF.Scope,
		},
		Operations: make([]RegistryOperation, len(src.Operations)),
	}
	for i, op := range src.Operations {
		op.ErrorSpecs = slices.Clone(op.ErrorSpecs)
		op.SensitiveInputFields = slices.Clone(op.SensitiveInputFields)
		op.InputSchemaJSON = bytes.Clone(op.InputSchemaJSON)
		op.OutputSchemaJSON = bytes.Clone(op.OutputSchemaJSON)
		dst.Operations[i] = op
	}
	return dst
}

func collectSensitiveInputFields(in schema.InputSchema) []string {
	var out []string
	var walk func(prefix string, fields []schema.FieldSchema)
	walk = func(prefix string, fields []schema.FieldSchema) {
		for _, f := range fields {
			path := f.Name
			if prefix != "" {
				path = prefix + "." + f.Name
			}
			if f.Privacy == schema.PrivacySensitive {
				out = append(out, path)
			}
			if len(f.Children) > 0 {
				walk(path, f.Children)
			}
			if f.Element != nil && f.Element.Privacy == schema.PrivacySensitive {
				out = append(out, path+"[]")
			}
		}
	}
	walk("body", in.Body)
	slices.Sort(out)
	return out
}

func sortRegistryOperations(ops []RegistryOperation) {
	slices.SortFunc(ops, func(a, b RegistryOperation) int {
		return strings.Compare(a.ID, b.ID)
	})
}
