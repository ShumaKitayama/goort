package schema

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"time"
)

const (
	ProfileInteractiveRead  = "InteractiveRead"
	ProfileInteractiveWrite = "InteractiveWrite"

	DefaultGlobalConcurrency = 48
	DefaultReadConcurrency   = 32
	DefaultWriteConcurrency  = 16
	DefaultReadDeadline      = 5 * time.Second
	DefaultWriteDeadline     = 10 * time.Second
	DefaultWriteBodyBytes    = 1 * 1024 * 1024
	DefaultResponseBytes     = 4 * 1024 * 1024
)

// SREOptions holds the raw SRE configuration fields from goort.Options.
// Zero values select defaults; negative values are invalid.
type SREOptions struct {
	Deadline             time.Duration
	MaxBodyBytes         int64
	MaxResponseBytes     int64
	MaxGlobalConcurrency int
	MaxReadConcurrency   int
	MaxWriteConcurrency  int
	MaxConcurrency       int
}

// ResolvedSRELimits holds the canonical resolved effective SRE bounds for a route.
type ResolvedSRELimits struct {
	Profile               string
	Deadline              time.Duration
	DeadlineNs            int64
	DeadlineMs            int64
	MaxBodyBytes          int64
	MaxResponseBytes      int64
	MaxProfileConcurrency int
	MaxGlobalConcurrency  int
}

// ResolveAppConcurrency resolves App-level global, read, and write concurrency caps.
func ResolveAppConcurrency(opts SREOptions) (globalCap, readCap, writeCap int) {
	globalCap = cmp.Or(opts.MaxGlobalConcurrency, DefaultGlobalConcurrency)
	readCap = cmp.Or(opts.MaxConcurrency, opts.MaxReadConcurrency, DefaultReadConcurrency)
	writeCap = cmp.Or(opts.MaxConcurrency, opts.MaxWriteConcurrency, DefaultWriteConcurrency)
	return globalCap, readCap, writeCap
}

// ValidateSREOptions rejects any negative SRE option values.
func ValidateSREOptions(opts SREOptions) error {
	for _, item := range []struct {
		name string
		val  int
	}{
		{"MaxGlobalConcurrency", opts.MaxGlobalConcurrency},
		{"MaxReadConcurrency", opts.MaxReadConcurrency},
		{"MaxWriteConcurrency", opts.MaxWriteConcurrency},
		{"MaxConcurrency", opts.MaxConcurrency},
	} {
		if item.val < 0 {
			return fmt.Errorf("%s must not be negative", item.name)
		}
	}
	if opts.Deadline < 0 || opts.MaxBodyBytes < 0 || opts.MaxResponseBytes < 0 {
		return errors.New("negative SRE limits are not allowed")
	}
	return nil
}

// ResolveProfile applies the method-based default profile and rejects unknown profiles.
func ResolveProfile(profile, method string) (string, bool) {
	switch profile {
	case ProfileInteractiveRead, ProfileInteractiveWrite:
		return profile, true
	case "":
		if method == http.MethodGet || method == http.MethodHead {
			return ProfileInteractiveRead, true
		}
		return ProfileInteractiveWrite, true
	default:
		return "", false
	}
}

// ResolveEffectiveLimits deterministically computes the effective SRE limits shared
// identically by Runtime (goort.New) and Static Analysis (AGC).
func ResolveEffectiveLimits(opts SREOptions, profile, method string) (ResolvedSRELimits, error) {
	if err := ValidateSREOptions(opts); err != nil {
		return ResolvedSRELimits{}, err
	}
	effProfile, ok := ResolveProfile(profile, method)
	if !ok {
		return ResolvedSRELimits{}, fmt.Errorf("unknown profile %q", profile)
	}

	globalCap, readCap, writeCap := ResolveAppConcurrency(opts)

	var dl time.Duration
	var body, resp int64
	var profCap int
	if effProfile == ProfileInteractiveRead {
		dl = DefaultReadDeadline
		body = 0
		resp = DefaultResponseBytes
		profCap = readCap
	} else {
		dl = DefaultWriteDeadline
		body = DefaultWriteBodyBytes
		resp = DefaultResponseBytes
		profCap = writeCap
	}

	if opts.Deadline != 0 {
		dl = opts.Deadline
	}
	// GET and HEAD never accept a request body regardless of Options.MaxBodyBytes or Profile.
	if method == http.MethodGet || method == http.MethodHead {
		body = 0
	} else if opts.MaxBodyBytes != 0 && effProfile != ProfileInteractiveRead {
		body = opts.MaxBodyBytes
	}
	if opts.MaxResponseBytes != 0 {
		resp = opts.MaxResponseBytes
	}

	return ResolvedSRELimits{
		Profile:               effProfile,
		Deadline:              dl,
		DeadlineNs:            dl.Nanoseconds(),
		DeadlineMs:            dl.Milliseconds(),
		MaxBodyBytes:          body,
		MaxResponseBytes:      resp,
		MaxProfileConcurrency: profCap,
		MaxGlobalConcurrency:  globalCap,
	}, nil
}

// ValidateRouteBodyLimits enforces R03 invariants shared identically by Runtime and AGC:
// routes declaring a Body section (including empty Body struct{}) MUST NOT use InteractiveRead
// and MUST resolve a strictly positive effective MaxBodyBytes.
func ValidateRouteBodyLimits(hasBody bool, resolved ResolvedSRELimits) error {
	if !hasBody {
		return nil
	}
	if resolved.Profile == ProfileInteractiveRead {
		return errors.New("InteractiveRead profile is not allowed on routes with a Body; use InteractiveWrite")
	}
	if resolved.MaxBodyBytes <= 0 {
		return fmt.Errorf("effective MaxBodyBytes must be > 0 on routes with a Body (got %d)", resolved.MaxBodyBytes)
	}
	return nil
}
