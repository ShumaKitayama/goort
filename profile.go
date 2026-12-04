package goort

import "time"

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
const DefaultGlobalConcurrency = 48

// resolveProfile applies the method-based default and rejects unknown profiles.
func resolveProfile(p Profile, method string) (Profile, bool) {
	switch p {
	case InteractiveRead, InteractiveWrite:
		return p, true
	case "":
		if method == "GET" || method == "HEAD" {
			return InteractiveRead, true
		}
		return InteractiveWrite, true
	default:
		return "", false
	}
}

func defaultLimitsFor(p Profile, method string) Limits {
	p, _ = resolveProfile(p, method)
	if p == InteractiveRead {
		return Limits{
			Deadline:         5 * time.Second,
			MaxBodyBytes:     0,
			MaxResponseBytes: 4 * 1024 * 1024,
			MaxConcurrency:   32,
		}
	}
	return Limits{
		Deadline:         10 * time.Second,
		MaxBodyBytes:     1 * 1024 * 1024,
		MaxResponseBytes: 4 * 1024 * 1024,
		MaxConcurrency:   16,
	}
}
