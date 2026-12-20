package contractext

import (
	"strings"
	"testing"
)

func TestVerifyFarkas_ValidExactRationalProof(t *testing.T) {
	cert := &FarkasCertificate{
		Theorem:   "a2a_refutation:buyer_policy",
		Variables: []string{"u:price"},
		Constraints: []LinearConstraint{
			{Label: "E_OVER_BUYER_BUDGET", Coeffs: map[string]int64{"u:price": 1}, RHS: 7000},
			{Label: "E_BELOW_MIN_MARGIN", Coeffs: map[string]int64{"u:price": -1}, RHS: -7600},
		},
		Multipliers:      []string{"1", "1"},
		ContradictionRHS: "-600",
	}
	if err := VerifyFarkas(cert); err != nil {
		t.Fatalf("expected valid Farkas cert, got error: %v", err)
	}
	if err := VerifyFarkasBindsConstraint(cert, LinearConstraint{
		Label:  "E_BELOW_MIN_MARGIN",
		Coeffs: map[string]int64{"u:price": -1},
		RHS:    -7600,
	}); err != nil {
		t.Fatalf("expected seller constraint binding to pass, got: %v", err)
	}
}

func TestVerifyFarkas_RejectsForgeries(t *testing.T) {
	cases := []struct {
		name    string
		cert    *FarkasCertificate
		wantErr string
	}{
		{
			name: "negative multiplier",
			cert: &FarkasCertificate{
				Variables: []string{"u:price"},
				Constraints: []LinearConstraint{
					{Label: "c1", Coeffs: map[string]int64{"u:price": 1}, RHS: 7000},
					{Label: "c2", Coeffs: map[string]int64{"u:price": 1}, RHS: 7600},
				},
				Multipliers:      []string{"1", "-1"},
				ContradictionRHS: "-600",
			},
			wantErr: "negative multiplier",
		},
		{
			name: "non-canceling variable",
			cert: &FarkasCertificate{
				Variables: []string{"u:price"},
				Constraints: []LinearConstraint{
					{Label: "c1", Coeffs: map[string]int64{"u:price": 2}, RHS: 7000},
					{Label: "c2", Coeffs: map[string]int64{"u:price": -1}, RHS: -7600},
				},
				Multipliers:      []string{"1", "1"},
				ContradictionRHS: "-600",
			},
			wantErr: "fails cancellation",
		},
		{
			name: "smuggled undeclared variable",
			cert: &FarkasCertificate{
				Variables: []string{"u:price"},
				Constraints: []LinearConstraint{
					{Label: "c1", Coeffs: map[string]int64{"u:price": 1, "u:lead_days": 1}, RHS: 7000},
					{Label: "c2", Coeffs: map[string]int64{"u:price": -1}, RHS: -7600},
				},
				Multipliers:      []string{"1", "1"},
				ContradictionRHS: "-600",
			},
			wantErr: "u:lead_days",
		},
		{
			name: "tampered contradiction_rhs",
			cert: &FarkasCertificate{
				Variables: []string{"u:price"},
				Constraints: []LinearConstraint{
					{Label: "c1", Coeffs: map[string]int64{"u:price": 1}, RHS: 7000},
					{Label: "c2", Coeffs: map[string]int64{"u:price": -1}, RHS: -7600},
				},
				Multipliers:      []string{"1", "1"},
				ContradictionRHS: "-999",
			},
			wantErr: "declared contradiction_rhs",
		},
		{
			name: "non-negative RHS (feasible system)",
			cert: &FarkasCertificate{
				Variables: []string{"u:price"},
				Constraints: []LinearConstraint{
					{Label: "c1", Coeffs: map[string]int64{"u:price": 1}, RHS: 8500},
					{Label: "c2", Coeffs: map[string]int64{"u:price": -1}, RHS: -7600},
				},
				Multipliers:      []string{"1", "1"},
				ContradictionRHS: "900",
			},
			wantErr: "not strictly negative",
		},
		{
			name: "oversized rational string DoS guard",
			cert: &FarkasCertificate{
				Variables: []string{"u:price"},
				Constraints: []LinearConstraint{
					{Label: "c1", Coeffs: map[string]int64{"u:price": 1}, RHS: 7000},
					{Label: "c2", Coeffs: map[string]int64{"u:price": -1}, RHS: -7600},
				},
				Multipliers:      []string{strings.Repeat("9", MaxFarkasRationalLen+1), "1"},
				ContradictionRHS: "-600",
			},
			wantErr: "out of bounds",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := VerifyFarkas(tc.cert)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected error containing %q, got %q", tc.wantErr, err.Error())
			}
		})
	}
}
