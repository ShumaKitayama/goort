package goort

import (
	"context"

	"github.com/ShumaKitayama/goort/internal/runtime"
)

// RequestInfo is the safe metadata provided to an Observer when a request starts.
// OperationID is empty and RoutePattern is empty for requests that matched no route.
type RequestInfo = runtime.RequestInfo

// RequestResult is the safe outcome metadata provided when a request ends.
// ErrorCode is a fixed GOort or declared error code, never a raw error string.
type RequestResult = runtime.RequestResult

// Observer is the minimal, standard-library-only observation boundary.
// Start may return a derived context (for example carrying a span) and an end
// function that is invoked exactly once. Panics raised by either are recovered
// and never affect authentication, authorization, permits or the response.
// A blocking observer blocks only its own request; GOort does not preempt it.
type Observer interface {
	Start(ctx context.Context, info RequestInfo) (context.Context, func(RequestResult))
}
