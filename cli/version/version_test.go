package version

import "testing"

func TestIsNewer(t *testing.T) {
	cases := []struct {
		cur, cand string
		want      bool
	}{
		{"20261205", "20261207", true},
		{"20261207", "20261207.1", true},
		{"v20261207.1", "20261207.2", true},
		{"20261207-dev", "20261207", true},
		{"20261207", "", false},
		{"20261207", "not-a-ver", false},
		{"20261207", "20261205", false},
		{"20261207.2", "20261207.1", false},
	}
	for _, tc := range cases {
		if got := IsNewer(tc.cur, tc.cand); got != tc.want {
			t.Errorf("IsNewer(%q, %q) = %v, want %v", tc.cur, tc.cand, got, tc.want)
		}
	}
}
