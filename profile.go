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

func defaultLimitsFor(p Profile, method string) Limits {
	if p == "" {
		if method == "GET" || method == "HEAD" {
			p = InteractiveRead
		} else {
			p = InteractiveWrite
		}
	}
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
