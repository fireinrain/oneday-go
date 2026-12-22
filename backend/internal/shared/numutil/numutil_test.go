package numutil

import "testing"

// 期望值由 Python round() 生成。
func TestRoundMatchesPython(t *testing.T) {
	cases := []struct {
		in     float64
		digits int
		want   float64
	}{
		{12345.0 / 1000, 2, 12.35},
		{2.675, 2, 2.67},
		{1.005, 2, 1.0},
		{-12.345, 2, -12.35},
		{66.666, 1, 66.7},
		{1.25, 1, 1.2},
		{1.35, 1, 1.4},
	}
	for _, tc := range cases {
		if got := Round(tc.in, tc.digits); got != tc.want {
			t.Errorf("Round(%v, %d) = %v, want %v", tc.in, tc.digits, got, tc.want)
		}
	}
}
