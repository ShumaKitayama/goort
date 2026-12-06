package goort

import "github.com/ShumaKitayama/goort/internal/privacy"

// Sensitive wraps a string-backed PII or secret value and prevents accidental
// exposure via fmt, slog, JSON, or text marshaling.
type Sensitive[T ~string] = privacy.Sensitive[T]
