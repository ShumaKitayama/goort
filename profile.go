package goort

import (
	"time"

	"github.com/ShumaKitayama/goort/internal/schema"
)

// Profile selects conservative SRE execution defaults for a route.
type Profile string

const (
	InteractiveRead  Profile = "InteractiveRead"
	InteractiveWrite Profile = "InteractiveWrite"
)

// Limits holds resolved SRE runtime bounds for a route.
type Limits struct {
	Deadline         time.Duration
	MaxBodyBytes     int64
	MaxResponseBytes int64
	MaxConcurrency   int
}

// DefaultGlobalConcurrency is the provisional App-wide concurrency cap
// (sum of the default Read and Write profile caps); to be evaluated by load tests.
const DefaultGlobalConcurrency = schema.DefaultGlobalConcurrency

// resolveProfile applies the method-based default and rejects unknown profiles.
func resolveProfile(p Profile, method string) (Profile, bool) {
	eff, ok := schema.ResolveProfile(string(p), method)
	return Profile(eff), ok
}

func defaultLimitsFor(p Profile, method string) Limits {
	res, _ := schema.ResolveEffectiveLimits(schema.SREOptions{}, string(p), method)
	return Limits{
		Deadline:         res.Deadline,
		MaxBodyBytes:     res.MaxBodyBytes,
		MaxResponseBytes: res.MaxResponseBytes,
		MaxConcurrency:   res.MaxProfileConcurrency,
	}
}
