package schema

import (
	"fmt"
	"regexp"
	"strings"
)

var operationIDRe = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)

// ValidateOperationID enforces the canonical dot-separated lowercase ASCII operation ID format.
func ValidateOperationID(id string) error {
	if !operationIDRe.MatchString(id) {
		return fmt.Errorf("invalid operation ID %q: must match ^[a-z][a-z0-9_]*(\\.[a-z][a-z0-9_]*)+$", id)
	}
	return nil
}

// ParseAndValidatePath validates a route pattern and checks 1-to-1 correspondence
// with declared Path section fields. Returns the normalized ServeMux pattern.
func ParseAndValidatePath(pattern string, pathFields []FieldSchema) (muxPattern string, vars []string, err error) {
	if pattern == "" || !strings.HasPrefix(pattern, "/") {
		return "", nil, fmt.Errorf("path %q must start with '/'", pattern)
	}
	if len(pattern) > 1 && strings.HasSuffix(pattern, "/") {
		return "", nil, fmt.Errorf("path %q must not end with '/'", pattern)
	}

	seenVars := make(map[string]struct{})
	if pattern != "/" {
		for seg := range strings.SplitSeq(pattern[1:], "/") {
			if seg == "" {
				return "", nil, fmt.Errorf("path %q contains empty segment", pattern)
			}
			if strings.Contains(seg, "{") || strings.Contains(seg, "}") {
				if !strings.HasPrefix(seg, "{") || !strings.HasSuffix(seg, "}") {
					return "", nil, fmt.Errorf("path %q has partial wildcard segment %q", pattern, seg)
				}
				name := seg[1 : len(seg)-1]
				if strings.HasSuffix(name, "...") {
					return "", nil, fmt.Errorf("path %q uses forbidden multi-segment wildcard %q", pattern, seg)
				}
				if name == "" || strings.ContainsAny(name, "{}/") {
					return "", nil, fmt.Errorf("path %q has invalid variable %q", pattern, seg)
				}
				if _, dup := seenVars[name]; dup {
					return "", nil, fmt.Errorf("path %q has duplicate variable %q", pattern, name)
				}
				seenVars[name] = struct{}{}
				vars = append(vars, name)
			}
		}
	}

	if len(vars) != len(pathFields) {
		return "", nil, fmt.Errorf("path %q has %d variables, but Input.Path declares %d fields", pattern, len(vars), len(pathFields))
	}
	for _, pf := range pathFields {
		if _, ok := seenVars[pf.Name]; !ok {
			return "", nil, fmt.Errorf("Input.Path field %q is not present in path %q", pf.Name, pattern)
		}
	}

	if pattern == "/" {
		return "/{$}", nil, nil
	}
	return pattern, vars, nil
}
