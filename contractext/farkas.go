package contractext

import (
	"errors"
	"fmt"
	"maps"
	"math/big"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// LinearConstraint represents a linear inequality in canonical <= form:
//
//	sum_j (Coeffs[var_j] * var_j) <= RHS
type LinearConstraint struct {
	Label  string           `json:"label"`
	Coeffs map[string]int64 `json:"coeffs"`
	RHS    int64            `json:"rhs"`
}

var boundRequire = regexp.MustCompile(`\(require \((<=|>=) (\w+) (-?\d+)\) "(\w+)"`)

// QuotedBounds returns the one-variable bounds of a residual spec, such as (>= lead_days 5), in the form
// that `alang a2a refute` uses. It skips every other kind of requirement.
func QuotedBounds(residualAlang string) []LinearConstraint {
	var bounds []LinearConstraint
	for _, m := range boundRequire.FindAllStringSubmatch(residualAlang, -1) {
		limit, err := strconv.ParseInt(m[3], 10, 64)
		if err != nil {
			continue
		}
		sign := int64(1)
		if m[1] == ">=" {
			sign = -1
		}
		bounds = append(bounds, LinearConstraint{Label: m[4], Coeffs: map[string]int64{"u:" + m[2]: sign}, RHS: sign * limit})
	}
	return bounds
}

// FarkasCertificate is the exact JSON schema produced by `alang a2a refute`.
// It proves linear infeasibility via Farkas' Lemma: there exist multipliers y_i >= 0 such that:
//
//	1. For every variable v: sum_i (y_i * coeff_{i,v}) == 0
//	2. sum_i (y_i * rhs_i) == ContradictionRHS < 0
//
// Yielding the mathematical contradiction 0 <= ContradictionRHS < 0, independently checkable
// in pure rational arithmetic with ZERO trust in Z3 or any LLM.
type FarkasCertificate struct {
	Theorem          string             `json:"theorem"`
	Variables        []string           `json:"variables"`
	Constraints      []LinearConstraint `json:"constraints"`
	Multipliers      []string           `json:"multipliers"`
	ContradictionRHS string             `json:"contradiction_rhs"`
}

// Defensive bounds to prevent untrusted peers from triggering CPU/memory DoS
// with huge constraint matrices or arbitrarily long rational strings.
const (
	MaxFarkasConstraints = 1024
	MaxFarkasVariables   = 1024
	MaxFarkasRationalLen = 64
)

// VerifyFarkas independently verifies a Farkas dual refutation certificate using exact
// arbitrary-precision rational arithmetic (math/big.Rat) — zero Z3, zero floats.
func VerifyFarkas(cert *FarkasCertificate) error {
	if cert == nil {
		return fmt.Errorf("farkas: nil certificate")
	}
	if len(cert.Constraints) == 0 {
		return fmt.Errorf("farkas: empty constraints")
	}
	if len(cert.Constraints) > MaxFarkasConstraints {
		return fmt.Errorf("farkas: constraints count %d exceeds limit %d", len(cert.Constraints), MaxFarkasConstraints)
	}
	if len(cert.Multipliers) != len(cert.Constraints) {
		return fmt.Errorf("farkas: multipliers count (%d) != constraints count (%d)", len(cert.Multipliers), len(cert.Constraints))
	}

	zero := new(big.Rat)
	ys := make([]*big.Rat, len(cert.Multipliers))
	hasPositive := false
	for i, ms := range cert.Multipliers {
		trimmed := strings.TrimSpace(ms)
		if len(trimmed) == 0 || len(trimmed) > MaxFarkasRationalLen {
			return fmt.Errorf("farkas: multiplier[%d] length %d out of bounds (1..%d)", i, len(trimmed), MaxFarkasRationalLen)
		}
		y, ok := new(big.Rat).SetString(trimmed)
		if !ok {
			return fmt.Errorf("farkas: invalid rational multiplier[%d]=%q", i, ms)
		}
		if y.Sign() < 0 {
			return fmt.Errorf("farkas: negative multiplier[%d]=%s violates Farkas non-negativity", i, y.RatString())
		}
		if y.Sign() > 0 {
			hasPositive = true
		}
		ys[i] = y
	}
	if !hasPositive {
		return fmt.Errorf("farkas: all multipliers are zero")
	}

	// Collect the FULL union of variables from both cert.Variables and every constraint.Coeffs
	// so a forged certificate cannot smuggle uncanceled variables outside cert.Variables.
	varSet := make(map[string]struct{}, len(cert.Variables))
	for _, v := range cert.Variables {
		varSet[v] = struct{}{}
	}
	for _, c := range cert.Constraints {
		for v := range c.Coeffs {
			varSet[v] = struct{}{}
		}
	}
	if len(varSet) > MaxFarkasVariables {
		return fmt.Errorf("farkas: variable count %d exceeds limit %d", len(varSet), MaxFarkasVariables)
	}
	allVars := make([]string, 0, len(varSet))
	for v := range varSet {
		allVars = append(allVars, v)
	}
	sort.Strings(allVars)

	// 1. Verify sum_i (y_i * coeff_{i,v}) == 0 for EVERY variable v.
	for _, v := range allVars {
		sum := new(big.Rat)
		for i, c := range cert.Constraints {
			if coeff, ok := c.Coeffs[v]; ok && coeff != 0 {
				term := new(big.Rat).Mul(ys[i], big.NewRat(coeff, 1))
				sum.Add(sum, term)
			}
		}
		if sum.Cmp(zero) != 0 {
			return fmt.Errorf("farkas: variable %q fails cancellation: sum=%s (expected 0)", v, sum.RatString())
		}
	}

	// 2. Verify sum_i (y_i * rhs_i) == ContradictionRHS < 0.
	rhsSum := new(big.Rat)
	for i, c := range cert.Constraints {
		term := new(big.Rat).Mul(ys[i], big.NewRat(c.RHS, 1))
		rhsSum.Add(rhsSum, term)
	}
	declaredTrimmed := strings.TrimSpace(cert.ContradictionRHS)
	if len(declaredTrimmed) == 0 || len(declaredTrimmed) > MaxFarkasRationalLen {
		return fmt.Errorf("farkas: contradiction_rhs length %d out of bounds (1..%d)", len(declaredTrimmed), MaxFarkasRationalLen)
	}
	declaredRHS, ok := new(big.Rat).SetString(declaredTrimmed)
	if !ok {
		return fmt.Errorf("farkas: invalid contradiction_rhs %q", cert.ContradictionRHS)
	}
	if rhsSum.Cmp(declaredRHS) != 0 {
		return fmt.Errorf("farkas: computed RHS %s != declared contradiction_rhs %s", rhsSum.RatString(), declaredRHS.RatString())
	}
	if rhsSum.Sign() >= 0 {
		return fmt.Errorf("farkas: RHS sum %s is not strictly negative (no contradiction proven)", rhsSum.RatString())
	}
	return nil
}

// VerifyFarkasBindsConstraint ensures that after VerifyFarkas passes, the certificate actually
// relies (with strictly positive multiplier) on at least one expected peer constraint — preventing a
// malicious peer from submitting an unrelated self-contradictory Farkas proof.
func VerifyFarkasBindsConstraint(cert *FarkasCertificate, expected ...LinearConstraint) error {
	if err := VerifyFarkas(cert); err != nil {
		return err
	}
	for i, c := range cert.Constraints {
		y, ok := new(big.Rat).SetString(strings.TrimSpace(cert.Multipliers[i]))
		if !ok || y.Sign() <= 0 {
			continue
		}
		for _, e := range expected {
			if c.Label == e.Label && c.RHS == e.RHS && maps.Equal(c.Coeffs, e.Coeffs) {
				return nil
			}
		}
	}
	return errors.New("farkas: certificate does not actively bind any expected constraint")
}
