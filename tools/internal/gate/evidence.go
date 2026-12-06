package gate

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"
)

const evidenceClockSkewTolerance = 2 * time.Minute

// SignEvidence computes a deterministic HMAC-SHA256 signature over the canonical
// VerificationEvidence payload (excluding Signature itself) (A07).
func SignEvidence(ev VerificationEvidence, hmacKey []byte) (VerificationEvidence, error) {
	if len(hmacKey) == 0 {
		return VerificationEvidence{}, errors.New("evidence signing key is required")
	}
	if strings.TrimSpace(ev.Issuer) == "" {
		return VerificationEvidence{}, errors.New("evidence issuer is required for signing")
	}
	mac, err := computeEvidenceHMAC(ev, hmacKey)
	if err != nil {
		return VerificationEvidence{}, err
	}
	out := ev
	out.Signature = "hmac-sha256:" + mac
	return out, nil
}

// VerifyEvidence validates VerificationEvidence integrity, exit code, issuer, freshness,
// and HMAC-SHA256 signature when a key is provided or signing is required (A07).
func VerifyEvidence(ev VerificationEvidence, hmacKey []byte, now time.Time, requireSigned bool) error {
	if strings.TrimSpace(ev.CheckID) == "" {
		return errors.New("evidence checkId is required")
	}
	if ev.Status == CheckPass && ev.ExitCode != 0 {
		return fmt.Errorf("evidence %s reports PASS with non-zero exitCode %d", ev.CheckID, ev.ExitCode)
	}
	if !ev.IssuedAt.IsZero() && ev.IssuedAt.After(now.Add(evidenceClockSkewTolerance)) {
		return fmt.Errorf("evidence %s issuedAt %s is in the future", ev.CheckID, ev.IssuedAt.Format(time.RFC3339))
	}
	if !ev.ExpiresAt.IsZero() && now.After(ev.ExpiresAt) {
		return fmt.Errorf("evidence %s expired at %s", ev.CheckID, ev.ExpiresAt.Format(time.RFC3339))
	}
	if requireSigned || len(hmacKey) > 0 || ev.Signature != "" {
		if strings.TrimSpace(ev.Issuer) == "" {
			return fmt.Errorf("evidence %s is missing required issuer", ev.CheckID)
		}
		if len(hmacKey) == 0 {
			return fmt.Errorf("evidence %s requires HMAC verification key", ev.CheckID)
		}
		gotHex, ok := strings.CutPrefix(ev.Signature, "hmac-sha256:")
		if !ok || gotHex == "" {
			return fmt.Errorf("evidence %s is missing valid hmac-sha256 signature", ev.CheckID)
		}
		gotBytes, err := hex.DecodeString(gotHex)
		if err != nil {
			return fmt.Errorf("evidence %s has malformed signature hex: %w", ev.CheckID, err)
		}
		wantHex, err := computeEvidenceHMAC(ev, hmacKey)
		if err != nil {
			return err
		}
		wantBytes, err := hex.DecodeString(wantHex)
		if err != nil {
			return err
		}
		if !hmac.Equal(gotBytes, wantBytes) {
			return fmt.Errorf("evidence %s HMAC signature mismatch", ev.CheckID)
		}
	}
	return nil
}

func computeEvidenceHMAC(ev VerificationEvidence, hmacKey []byte) (string, error) {
	payload := ev
	payload.Signature = ""
	raw, err := jsonv2.Marshal(payload, jsonv2.Deterministic(true))
	if err != nil {
		return "", fmt.Errorf("marshal evidence payload: %w", err)
	}
	mac := hmac.New(sha256.New, hmacKey)
	mac.Write(raw)
	return hex.EncodeToString(mac.Sum(nil)), nil
}
