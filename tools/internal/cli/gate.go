package cli

import (
	"context"
	"encoding/base64"
	jsonv2 "encoding/json/v2"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/ShumaKitayama/goort/tools/internal/gate"
	"github.com/ShumaKitayama/goort/tools/internal/protocol"
)

var forbiddenSelfAttestedFlags = []string{
	"trusted",
	"tier",
	"approved",
	"skip-required-verification",
	"parity-result",
}

func runGate(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	// §29.2: Explicitly reject any self-attested trust/approval/parity flags before parsing.
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if !strings.HasPrefix(arg, "-") {
			continue
		}
		trimmed := strings.TrimLeft(arg, "-")
		name, _, _ := strings.Cut(trimmed, "=")
		lower := strings.ToLower(name)
		for _, forb := range forbiddenSelfAttestedFlags {
			if lower == forb {
				fmt.Fprintf(stderr, "goort gate: forbidden self-attested flag --%s is not permitted\n", name)
				return 2
			}
		}
	}

	fs := flag.NewFlagSet("gate", flag.ContinueOnError)
	fs.SetOutput(stderr)

	var (
		baseContracts      string
		policyPath         string
		candidateDir       string
		candidateSnapshots string
		contextPath        string
		reviewsPath        string
		evidencePath       string
		githubAPI          string
		format             string
		jsonFlag           bool
		timeout            time.Duration
	)
	fs.StringVar(&baseContracts, "base-contracts", "", "trusted baseline contracts directory")
	fs.StringVar(&policyPath, "policy", "", "trusted policy JSON file (or 'builtin')")
	fs.StringVar(&candidateDir, "candidate-dir", ".", "candidate Go workspace directory")
	fs.StringVar(&candidateDir, "dir", ".", "alias for --candidate-dir")
	fs.StringVar(&candidateSnapshots, "candidate-snapshots", "", "candidate contract snapshot directory (default: <candidate-dir>/.goort/contracts)")
	fs.StringVar(&contextPath, "context", "", "trusted ProtectedContext JSON file (required)")
	fs.StringVar(&reviewsPath, "reviews", "", "local simulation review fixture JSON file")
	fs.StringVar(&evidencePath, "evidence", "", "trusted controller VerificationEvidence JSON file")
	fs.StringVar(&githubAPI, "github-api", "", "GitHub REST API base URL (reads GITHUB_TOKEN in verifier only)")
	fs.StringVar(&format, "format", "text", "output format (text|json)")
	fs.BoolVar(&jsonFlag, "json", false, "output JSON (alias for --format=json)")
	fs.DurationVar(&timeout, "timeout", 0, "gate evaluation timeout")

	if err := fs.Parse(args); err != nil {
		return 2
	}
	if jsonFlag {
		format = "json"
	}
	if format != "text" && format != "json" {
		fmt.Fprintf(stderr, "goort gate: unsupported --format %q\n", format)
		return 2
	}
	if strings.TrimSpace(contextPath) == "" {
		fmt.Fprintln(stderr, "goort gate: --context=<path> is required")
		return 2
	}

	pc, err := gate.LoadProtectedContextFile(contextPath)
	if err != nil {
		fmt.Fprintf(stderr, "goort gate: %v\n", err)
		return 2
	}

	var evidence []gate.VerificationEvidence
	if strings.TrimSpace(evidencePath) != "" {
		rawEv, err := os.ReadFile(evidencePath)
		if err != nil {
			fmt.Fprintf(stderr, "goort gate: read evidence: %v\n", err)
			return 2
		}
		if err := jsonv2.Unmarshal(rawEv, &evidence, jsonv2.RejectUnknownMembers(true)); err != nil {
			fmt.Fprintf(stderr, "goort gate: decode evidence: %v\n", err)
			return 2
		}
	}

	// Trusted controller configuration is independent of the candidate and the JSON context.
	var hmacKey []byte
	if encoded := os.Getenv("GOORT_EVIDENCE_HMAC_KEY"); encoded != "" {
		hmacKey, err = base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(hmacKey) < 32 {
			fmt.Fprintln(stderr, "goort gate: GOORT_EVIDENCE_HMAC_KEY must be base64 for at least 32 bytes")
			return 2
		}
	}
	var expectedGateAppID int64
	if configured := os.Getenv("GOORT_GATE_APP_ID"); configured != "" {
		expectedGateAppID, err = strconv.ParseInt(configured, 10, 64)
		if err != nil || expectedGateAppID <= 0 {
			fmt.Fprintln(stderr, "goort gate: GOORT_GATE_APP_ID must be a positive GitHub App ID")
			return 2
		}
	}

	var prov gate.ReviewProvider
	if strings.TrimSpace(reviewsPath) != "" || pc.ExecutionContext == "local_simulation" {
		prov = gate.LocalSimulationProvider{ReviewsPath: reviewsPath}
	} else {
		prov = &gate.GitHubReviewProvider{
			BaseURL: githubAPI,
			Token:   os.Getenv("GITHUB_TOKEN"),
		}
	}

	runCtx := ctx
	var cancel context.CancelFunc = func() {}
	if timeout > 0 {
		runCtx, cancel = context.WithTimeout(ctx, timeout)
	}
	defer cancel()

	report, exitCode := gate.EvaluateGate(runCtx, gate.GateRequest{
		Context:               pc,
		Verifier:              gate.ResolveVerifierIdentity("", "cli_binary"),
		BaseContractsDir:      baseContracts,
		PolicyPath:            policyPath,
		CandidateDir:          candidateDir,
		CandidateSnapshotsDir: candidateSnapshots,
		Provider:              prov,
		Evidence:              evidence,
		EvidenceHMACKey:       hmacKey,
		ExpectedGateAppID:     expectedGateAppID,
	})

	if format == "json" {
		env := protocol.NewEnvelope("gate")
		env.ExitCode = exitCode
		env.Status = string(report.FinalDecision)
		env.Verification = &protocol.VerificationSummary{
			StaticAnalysis:        string(report.Stages.StaticAnalysis),
			RuntimeRegistryParity: string(report.Stages.RuntimeRegistryParity),
			BusinessAuthorization: string(report.Stages.IndependentTests),
		}
		env.Data = map[string]any{
			"gate": report,
		}
		if report.Error != "" {
			env.Error = report.Error
		}
		_ = protocol.EncodeJSON(stdout, env)
		return exitCode
	}

	fmt.Fprintf(stdout, "Gate Decision: %s (ratchet=%s trustTier=%d enforcement=%s)\n",
		report.FinalDecision, report.RatchetDecision, report.TrustTier, report.EnforcementLevel)
	fmt.Fprintf(stdout, "Repository: %s  PR: %s  Base: %s  Head: %s\n",
		report.RepositoryIdentity, report.PullRequestIdentity, report.BaseCommit, report.CandidateHead)
	fmt.Fprintf(stdout, "Approval Subject Digest: %s\n", report.ApprovalSubjectDigest)
	fmt.Fprintf(stdout, "Stages: static=%s snapshot=%s policy=%s approval=%s parity=%s tests=%s\n",
		report.Stages.StaticAnalysis, report.Stages.SnapshotReconciliation, report.Stages.PolicyEvaluation,
		report.Stages.ApprovalVerification, report.Stages.RuntimeRegistryParity, report.Stages.IndependentTests)
	if len(report.UnsatisfiedRequirements) > 0 {
		fmt.Fprintf(stdout, "Unsatisfied Requirements: %s\n", strings.Join(report.UnsatisfiedRequirements, ", "))
	}
	if report.Error != "" {
		fmt.Fprintf(stdout, "Detail: %s\n", report.Error)
	}
	return exitCode
}
