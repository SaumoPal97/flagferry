package model

import "testing"

func TestDriftSummary(t *testing.T) {
	for _, tc := range []struct {
		drifted, total int
		want           string
	}{
		{1, 1, "1 of 1 flag differs"},
		{1, 9, "1 of 9 flags differs"},
		{3, 9, "3 of 9 flags differ"},
	} {
		if got := DriftSummary(tc.drifted, tc.total); got != tc.want {
			t.Errorf("DriftSummary(%d, %d) = %q, want %q", tc.drifted, tc.total, got, tc.want)
		}
	}
}
