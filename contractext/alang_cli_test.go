package contractext

import "testing"

func TestCheckVersion(t *testing.T) {
	for out, ok := range map[string]bool{
		"alang 2.4.3\n":  true,
		"alang 2.4.10\n": true,
		"alang 2.5.0\n":  true,
		"alang 3.0.0\n":  true,
		"alang 2.4.2\n":  false,
		"alang 1.9.9\n":  false,
		"alang dev\n":    false,
		"":               false,
	} {
		if err := checkVersion(out); (err == nil) != ok {
			t.Errorf("checkVersion(%q) = %v", out, err)
		}
	}
}
