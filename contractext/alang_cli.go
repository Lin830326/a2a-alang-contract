package contractext

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

// MinVersion is the first alang release whose `cert verify` proves every claim in a certificate again.
// Older releases accept false claims, so they cannot check a certificate from an untrusted seller.
const MinVersion = "2.4.3"

// AlangCLI provides a safe, zero-shell-injection wrapper around the local `alang` (>= MinVersion) binary.
type AlangCLI struct {
	Binary string
}

// NewAlangCLI creates a CLI wrapper, defaulting to `alang` on PATH.
func NewAlangCLI(binary string) *AlangCLI {
	if strings.TrimSpace(binary) == "" {
		binary = "alang"
	}
	return &AlangCLI{Binary: binary}
}

// KeyPair holds the hex-encoded Ed25519 keypair returned by `alang a2a keygen`.
type KeyPair struct {
	PrivKey string `json:"priv_key"`
	PubKey  string `json:"pub_key"`
}

// ResidualResult is the parsed output of `alang a2a partial-eval --redact-known`.
type ResidualResult struct {
	Unit             string          `json:"unit"`
	UnknownFields    []string        `json:"unknown_fields"`
	UnsatImmediately bool            `json:"unsat_immediately"`
	ResidualAlang    string          `json:"residual_alang"`
	ResidualALIR     string          `json:"residual_alir"`
	WorldHash        string          `json:"world_hash"`
	PrivacyNotice    string          `json:"privacy_notice"`
	RawJSON          json.RawMessage `json:"-"`
}

// SolveResult is the parsed output of `alang a2a solve`.
type SolveResult struct {
	OK             bool           `json:"ok"`
	Status         string         `json:"status"`
	PublicProposal map[string]any `json:"public_proposal"`
	Witness        map[string]any `json:"witness"`
	UnsatCore      []string       `json:"unsat_core"`
}

// CertVerifyResult is the parsed output of `alang cert verify`.
type CertVerifyResult struct {
	OK                bool `json:"ok"`
	IntegrityOK       bool `json:"integrity_ok"`
	SignatureVerified bool `json:"signature_verified"`
	Verified          int  `json:"verified"`
	// Results names the units that have a certificate. `alang cert verify` does not report the others.
	Results []CertUnitResult `json:"results"`
}

// CertUnitResult is the result for one certificate.
type CertUnitResult struct {
	Unit string `json:"unit"`
	OK   bool   `json:"ok"`
}

// RunResult is the parsed output of `alang run`.
type RunResult struct {
	OK         bool     `json:"ok"`
	Kind       string   `json:"kind"`
	Unit       string   `json:"unit"`
	Violations []any    `json:"violations,omitempty"`
	ErrorCodes []string `json:"error_codes,omitempty"`
}

func (c *AlangCLI) runCmd(ctx context.Context, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, c.Binary, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		// Some alang commands (like `solve` on UNSAT or `run` on rule violation) return non-zero
		// while still writing structured JSON to stdout. Return stdout alongside the error.
		// The arguments can hold the private key, so the error names only the command, such as `cert issue`.
		return stdout.Bytes(), fmt.Errorf("alang %s failed: %w (stderr: %s)", strings.Join(args[:min(2, len(args))], " "), err, strings.TrimSpace(stderr.String()))
	}
	return stdout.Bytes(), nil
}

// checkVersion reads the output of `alang version` and refuses releases before MinVersion.
func checkVersion(out string) error {
	var have, want [3]int
	if _, err := fmt.Sscanf(MinVersion, "%d.%d.%d", &want[0], &want[1], &want[2]); err != nil {
		return err
	}
	if _, err := fmt.Sscanf(out, "alang %d.%d.%d", &have[0], &have[1], &have[2]); err != nil {
		return fmt.Errorf("cannot read the alang version from %q", out)
	}
	if slices.Compare(have[:], want[:]) < 0 {
		return fmt.Errorf("%s cannot check certificates from other agents, install alang >= %s", strings.TrimSpace(out), MinVersion)
	}
	return nil
}

// Keygen generates an Ed25519 keypair via `alang a2a keygen`.
func (c *AlangCLI) Keygen(ctx context.Context) (*KeyPair, error) {
	tmpDir, err := os.MkdirTemp("", "alang-keygen-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	outPath := filepath.Join(tmpDir, "key.json")
	if _, err := c.runCmd(ctx, "a2a", "keygen", "--out", outPath); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		return nil, err
	}
	var kp KeyPair
	if err := json.Unmarshal(raw, &kp); err != nil {
		return nil, fmt.Errorf("decode keygen output: %w", err)
	}
	return &kp, nil
}

// PartialEval folds private known inputs locally and returns a secret-redacted symbolic residual.
func (c *AlangCLI) PartialEval(ctx context.Context, specPath, unit string, known map[string]any) (*ResidualResult, error) {
	tmpDir, err := os.MkdirTemp("", "alang-pe-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	knownPath := filepath.Join(tmpDir, "known.json")
	outPath := filepath.Join(tmpDir, "residual.json")
	knownBytes, err := json.Marshal(known)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(knownPath, knownBytes, 0o600); err != nil {
		return nil, err
	}

	if _, err := c.runCmd(ctx, "a2a", "partial-eval", specPath, "--unit", unit, "--known", "@"+knownPath, "--redact-known", "--out", outPath); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		return nil, err
	}
	var res ResidualResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return nil, fmt.Errorf("decode partial-eval output: %w", err)
	}
	res.RawJSON = json.RawMessage(raw)
	return &res, nil
}

// Solve combines the local peer policy with a remote symbolic residual and solves via Z3.
// Returns both SAT (optimal) and UNSAT (unsat_core) results cleanly without error.
func (c *AlangCLI) Solve(ctx context.Context, peerSpecPath, peerUnit string, known map[string]any, peerResidualJSON []byte, objective map[string]string, priority []string) (*SolveResult, error) {
	tmpDir, err := os.MkdirTemp("", "alang-solve-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	knownPath := filepath.Join(tmpDir, "known.json")
	resPath := filepath.Join(tmpDir, "residual.json")
	knownBytes, err := json.Marshal(known)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(knownPath, knownBytes, 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(resPath, peerResidualJSON, 0o600); err != nil {
		return nil, err
	}

	args := []string{"a2a", "solve", "--peer", peerSpecPath, "--unit", peerUnit, "--known", "@" + knownPath, "--residual", "@" + resPath}
	if len(objective) > 0 {
		objPath := filepath.Join(tmpDir, "objective.json")
		objBytes, err := json.Marshal(objective)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(objPath, objBytes, 0o600); err != nil {
			return nil, err
		}
		args = append(args, "--objective", "@"+objPath)
	}
	if len(priority) > 0 {
		args = append(args, "--priority", strings.Join(priority, ","))
	}

	out, runErr := c.runCmd(ctx, args...)
	var res SolveResult
	if jsonErr := json.Unmarshal(out, &res); jsonErr == nil && res.Status != "" {
		return &res, nil
	}
	if runErr != nil {
		return nil, runErr
	}
	return nil, fmt.Errorf("unexpected empty solve output: %s", string(out))
}

// Refute computes a standalone Farkas dual refutation certificate proving linear infeasibility
// between a local folded residual .alang spec and a remote peer residual JSON.
func (c *AlangCLI) Refute(ctx context.Context, localResidualAlang, localUnit string, peerResidualJSON []byte) (*FarkasCertificate, error) {
	tmpDir, err := os.MkdirTemp("", "alang-refute-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	specPath := filepath.Join(tmpDir, "local_residual.alang")
	peerResPath := filepath.Join(tmpDir, "peer_residual.json")
	outPath := filepath.Join(tmpDir, "farkas.json")
	if err := os.WriteFile(specPath, []byte(localResidualAlang), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(peerResPath, peerResidualJSON, 0o600); err != nil {
		return nil, err
	}

	if _, err := c.runCmd(ctx, "a2a", "refute", specPath, "--unit", localUnit, "--residual", "@"+peerResPath, "--out", outPath); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		return nil, err
	}
	var cert FarkasCertificate
	if err := json.Unmarshal(raw, &cert); err != nil {
		return nil, fmt.Errorf("decode farkas certificate: %w", err)
	}
	return &cert, nil
}

// CertIssue issues an Ed25519-signed Z3 Proof Certificate for specAlang.
func (c *AlangCLI) CertIssue(ctx context.Context, specAlang, privKeyHex string) (json.RawMessage, error) {
	tmpDir, err := os.MkdirTemp("", "alang-cert-issue-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	specPath := filepath.Join(tmpDir, "spec.alang")
	certPath := filepath.Join(tmpDir, "cert.json")
	if err := os.WriteFile(specPath, []byte(specAlang), 0o600); err != nil {
		return nil, err
	}
	if _, err := c.runCmd(ctx, "cert", "issue", specPath, "--priv", privKeyHex, "--out", certPath); err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(certPath)
	if err != nil {
		return nil, err
	}
	return json.RawMessage(raw), nil
}

// CertVerify independently verifies a Proof Certificate's integrity and Ed25519 signature.
// It refuses an alang binary older than MinVersion.
func (c *AlangCLI) CertVerify(ctx context.Context, specAlang string, certJSON json.RawMessage, trustPubHex string) (*CertVerifyResult, error) {
	version, err := c.runCmd(ctx, "version")
	if err != nil {
		return nil, err
	}
	if err := checkVersion(string(version)); err != nil {
		return nil, err
	}

	tmpDir, err := os.MkdirTemp("", "alang-cert-verify-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	specPath := filepath.Join(tmpDir, "spec.alang")
	certPath := filepath.Join(tmpDir, "cert.json")
	if err := os.WriteFile(specPath, []byte(specAlang), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(certPath, certJSON, 0o600); err != nil {
		return nil, err
	}

	out, runErr := c.runCmd(ctx, "cert", "verify", specPath, "--cert", certPath, "--require-sig", "--trust-pub", trustPubHex)
	var res CertVerifyResult
	if err := json.Unmarshal(out, &res); err == nil && (res.OK || res.Verified >= 0) {
		if runErr != nil && !res.OK {
			return &res, nil
		}
		return &res, nil
	}
	if runErr != nil {
		return nil, runErr
	}
	return nil, fmt.Errorf("unexpected cert verify output: %s", string(out))
}

// RunRule executes a compiled rule unit locally against concrete inputs (deterministic, 0 LLM tokens).
func (c *AlangCLI) RunRule(ctx context.Context, specPath, unit string, input map[string]any) (*RunResult, error) {
	tmpDir, err := os.MkdirTemp("", "alang-run-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	inPath := filepath.Join(tmpDir, "input.json")
	inBytes, err := json.Marshal(input)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(inPath, inBytes, 0o600); err != nil {
		return nil, err
	}

	out, runErr := c.runCmd(ctx, "run", specPath, "--unit", unit, "--input", "@"+inPath, "--exit-zero")
	var res RunResult
	if err := json.Unmarshal(out, &res); err == nil && res.Unit != "" {
		return &res, nil
	}
	if runErr != nil {
		return nil, runErr
	}
	return nil, fmt.Errorf("unexpected alang run output: %s", string(out))
}
