package worldruntime

import (
	"math"
	"testing"
)

// Exchange eligibility uses floor((246*max+102*min)/256) on widened
// coordinate differences, strictly below 1000; map zero aliases bootstrap.
// This contract does not alter other distance consumers.
func TestWithinExchangeDistanceOverflowAndBoundaries(t *testing.T) {
	cases := []struct {
		name              string
		lx, ly, rx, ry    int32
		leftMap, rightMap uint32
		want              bool
	}{
		{"overflow x", 0, 0, 16777216, 0, 1, 1, false},
		{"overflow y", 0, 0, 0, 16777216, 1, 1, false},
		{"extreme x", math.MinInt32, 0, math.MaxInt32, 0, 1, 1, false},
		{"extreme y", 0, math.MinInt32, 0, math.MaxInt32, 1, 1, false},
		{"inside", 0, 0, 1040, 0, 1, 1, true},
		{"edge", 0, 0, 1041, 0, 1, 1, false},
		{"negative inside", 0, 0, -1040, 0, 1, 1, true},
		{"negative edge", 0, 0, 0, -1041, 1, 1, false},
		{"diagonal floor inside", 0, 0, 700, 700, 1, 1, true},
		{"diagonal outside", 0, 0, -800, 600, 1, 1, false},
		{"map alias", 0, 0, 1040, 0, 0, 1, true},
		{"different map", 0, 0, 0, 0, 1, 2, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			left := visibilityCharacter("Left", 1, tc.leftMap, tc.lx, tc.ly)
			right := visibilityCharacter("Right", 2, tc.rightMap, tc.rx, tc.ry)
			if got := WithinExchangeDistance(left, right); got != tc.want {
				t.Errorf("forward: got %v want %v", got, tc.want)
			}
			if got := WithinExchangeDistance(right, left); got != tc.want {
				t.Errorf("reverse: got %v want %v", got, tc.want)
			}
		})
	}
}

func TestApproxDistanceMatchesLegacyOctileApproximation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		dx   int32
		dy   int32
		want int32
	}{
		{name: "origin", dx: 0, dy: 0, want: 0},
		{name: "axis under gate", dx: 1000, dy: 0, want: 960},
		{name: "negative axis under gate", dx: -1000, dy: 0, want: 960},
		{name: "axis just inside", dx: 1040, dy: 0, want: 999},
		{name: "axis at gate", dx: 1041, dy: 0, want: 1000},
		{name: "axis beyond gate", dx: 1042, dy: 0, want: 1001},
		{name: "equal axes", dx: 1000, dy: 1000, want: 1359},
		{name: "diagonal under edge", dx: 700, dy: 700, want: 951},
		{name: "mixed quadrant", dx: -800, dy: 600, want: 1007},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := ApproxDistance(tc.dx, tc.dy); got != tc.want {
				t.Fatalf("ApproxDistance(%d, %d) = %d, want %d", tc.dx, tc.dy, got, tc.want)
			}
		})
	}
}

func TestWithinExchangeDistanceRequiresSameMapAndStrictMaxDistance(t *testing.T) {
	t.Parallel()

	left := visibilityCharacter("Left", 0x02040101, 42, 1100, 2100)
	near := visibilityCharacter("Near", 0x02040102, 42, 1100+1040, 2100)
	edge := visibilityCharacter("Edge", 0x02040103, 42, 1100+1041, 2100)
	far := visibilityCharacter("Far", 0x02040104, 42, 1100+1042, 2100)
	otherMap := visibilityCharacter("OtherMap", 0x02040105, 43, 1100, 2100)

	if !WithinExchangeDistance(left, near) {
		t.Fatal("expected near peer inside exchange distance")
	}
	if WithinExchangeDistance(left, edge) {
		t.Fatal("expected ApproxDistance >= EXCHANGE_MAX_DISTANCE peer to fail closed")
	}
	if WithinExchangeDistance(left, far) {
		t.Fatal("expected far peer outside exchange distance")
	}
	if WithinExchangeDistance(left, otherMap) {
		t.Fatal("expected different-map peer to fail closed")
	}
}
