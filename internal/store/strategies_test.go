package store

import "testing"

func TestLockOrder(t *testing.T) {
	for _, tc := range []struct{ from, to, delta int64 }{
		{3, 9, -250}, {9, 3, 250},
	} {
		a, da, b, db := lockOrder(tc.from, tc.to, 250)
		if a != 3 || b != 9 || da != tc.delta || db != -tc.delta {
			t.Errorf("transfer %d to %d: got (%d,%d), (%d,%d)", tc.from, tc.to, a, da, b, db)
		}
	}
}
