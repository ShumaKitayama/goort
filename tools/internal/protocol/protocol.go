package protocol

import (
	"encoding/json/v2"
	"io"

	"github.com/ShumaKitayama/goort/tools/internal/agc"
)

const (
	ProtocolVersion = "0.1"
	CLIVersion      = "0.1.0-dev"
)

// ScopeInfo describes the static analysis boundary of a CLI response.
type ScopeInfo struct {
	Kind        string   `json:"kind"`
	Entrypoints []string `json:"entrypoints"`
	OperationID string   `json:"operationId,omitempty"`
	Projection  string   `json:"projection,omitempty"`
}

// VerificationSummary separates static checks from unexecuted runtime/business checks.
type VerificationSummary struct {
	StaticAnalysis        string `json:"staticAnalysis"`
	RuntimeRegistryParity string `json:"runtimeRegistryParity"`
	BusinessAuthorization string `json:"businessAuthorization"`
}

// Envelope is the canonical, versioned JSON output for all machine-readable CLI commands.
type Envelope struct {
	ProtocolVersion string               `json:"protocolVersion"`
	Command         string               `json:"command"`
	Status          string               `json:"status"`
	ExitCode        int                  `json:"exitCode"`
	Scope           *ScopeInfo           `json:"scope,omitempty"`
	Verification    *VerificationSummary `json:"verification,omitempty"`
	Diagnostics     []agc.Diagnostic     `json:"diagnostics"`
	Data            any                  `json:"data,omitempty"`
	Execution       *agc.ExecutionReport `json:"execution,omitempty"`
	Error           string               `json:"error,omitempty"`
}

// NewEnvelope initializes an Envelope with ProtocolVersion and a non-nil Diagnostics slice.
func NewEnvelope(command string) Envelope {
	return Envelope{
		ProtocolVersion: ProtocolVersion,
		Command:         command,
		Diagnostics:     []agc.Diagnostic{},
	}
}

// EncodeJSON writes deterministic canonical JSON to w with a trailing newline.
func EncodeJSON(w io.Writer, env Envelope) error {
	if env.Diagnostics == nil {
		env.Diagnostics = []agc.Diagnostic{}
	}
	b, err := json.Marshal(env, json.Deterministic(true))
	if err != nil {
		return err
	}
	_, err = w.Write(append(b, '\n'))
	return err
}
