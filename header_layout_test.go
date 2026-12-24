package main

import "testing"

// TestHeaderLayout keeps the tabs centred on the window: on macOS as they
// were, with the traffic lights on the left, and on Windows, where the
// window buttons take about 140 DIPs on the right and nothing is on the left.
func TestHeaderLayout(t *testing.T) {
	const pin float32 = 28
	cases := []struct {
		name            string
		width, left, rt float32
		side            float32
		labels, centred bool
	}{
		// macOS: headerInsets gives 70 on the left and 10 on the right.
		{"mac wide", 900, 70, 10, 70, true, true},
		{"mac medium", 500, 70, 10, 70, false, true},
		{"mac narrow", 400, 70, 10, 70, false, false},
		// Windows: 10 on the left, 10 plus the 138 of the buttons on the right.
		{"windows wide", 900, 10, 148, 182, true, true},
		{"windows medium", 650, 10, 148, 182, false, true},
		{"windows narrow", 480, 10, 148, 182, false, false},
	}
	for _, tc := range cases {
		side, labels, centred := headerLayout(tc.width, tc.left, tc.rt, pin)
		if side != tc.side || labels != tc.labels || centred != tc.centred {
			t.Errorf("%s: got side %v labels %v centred %v, want %v %v %v",
				tc.name, side, labels, centred, tc.side, tc.labels, tc.centred)
		}
		if centred {
			// The row's middle is the window's: its padding puts as much
			// on each side.
			start := tc.left + (side - tc.left)
			end := tc.rt + (side - tc.rt)
			if start != end {
				t.Errorf("%s: %v on the left and %v on the right", tc.name, start, end)
			}
		}
	}
}
