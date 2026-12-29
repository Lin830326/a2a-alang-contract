package contractext

import (
	"reflect"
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

func TestQuotedBounds(t *testing.T) {
	residual := `(rule seller_quote
  (inputs (price (int 1000 100000)) (lead_days (int 1 60)))
  (require (>= price 7600) "E_BELOW_MIN_MARGIN" (note "at least $700 above cost"))
  (require (<= lead_days 30) "E_LEAD_TIME_TOO_LONG")
  (require (>= price (+ lead_days 5000)) "E_RUSH_FEE"))`
	want := []LinearConstraint{
		{Label: "E_BELOW_MIN_MARGIN", Coeffs: map[string]int64{"u:price": -1}, RHS: -7600},
		{Label: "E_LEAD_TIME_TOO_LONG", Coeffs: map[string]int64{"u:lead_days": 1}, RHS: 30},
	}
	if got := QuotedBounds(residual); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestVerifyFarkasBindsConstraint(t *testing.T) {
	floor := LinearConstraint{Label: "E_BELOW_MIN_MARGIN", Coeffs: map[string]int64{"u:price": -1}, RHS: -7600}
	delivery := LinearConstraint{Label: "E_LEAD_TIME_TOO_SHORT", Coeffs: map[string]int64{"u:lead_days": -1}, RHS: -5}
	otherDelivery := delivery
	otherDelivery.RHS = -6
	// The proof uses the delivery bound. It also lists the floor, but with multiplier 0.
	cert := &FarkasCertificate{
		Constraints: []LinearConstraint{
			{Label: "E_LEAD_TIME_EXCEEDS_DEADLINE", Coeffs: map[string]int64{"u:lead_days": 1}, RHS: 4}, delivery, floor,
		},
		Multipliers:      []string{"1", "1", "0"},
		ContradictionRHS: "-1",
	}
	for name, tc := range map[string]struct {
		expected []LinearConstraint
		ok       bool
	}{
		"one of the bounds is used":   {[]LinearConstraint{floor, delivery}, true},
		"listed but not used":         {[]LinearConstraint{floor}, false},
		"same label, different limit": {[]LinearConstraint{otherDelivery}, false},
		"nothing expected":            {nil, false},
	} {
		if err := VerifyFarkasBindsConstraint(cert, tc.expected...); (err == nil) != tc.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}
