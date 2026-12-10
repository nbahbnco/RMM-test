package versionutil

import "testing"

func TestCleanAndCompare(t *testing.T) {
	cases := []struct {
		raw, want string
	}{
		{"v2.56.1.windows.1", "2.56.1"},
		{"Audacity-4.0.2", "4.0.2"},
		{"Greenshot-RELEASE-1.3.328", "1.3.328"},
		{"153.8.0esr", "153.8.0"},
		{"v0.32.1", "0.32.1"},
		{"1.21", "1.21"},
	}
	for _, tc := range cases {
		if got := Clean(tc.raw); got != tc.want {
			t.Fatalf("Clean(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}

	if Compare("1.21", "1.9") <= 0 {
		t.Fatal("expected 1.21 > 1.9")
	}
	if Compare("24.09.00.0", "24.09") != 0 {
		t.Fatal("expected 24.09.00.0 == 24.09")
	}
	if Compare("7.7.0", "7.7.0-rc.1") <= 0 {
		t.Fatal("expected stable 7.7.0 > 7.7.0-rc.1")
	}
}

func TestSatisfiesTarget(t *testing.T) {
	// Upgrade (unpinned): older installed must NOT satisfy -> triggers upgrade; equal/newer satisfies.
	if SatisfiesTarget("24.08.00.0", "26.06", false) {
		t.Fatal("older 24.08.00.0 must not satisfy target 26.06")
	}
	if !SatisfiesTarget("26.06.00.0", "26.06", false) {
		t.Fatal("26.06.00.0 should satisfy target 26.06")
	}
	if !SatisfiesTarget("7.0.32.2400", "7.0.32", false) {
		t.Fatal("7.0.32.2400 should satisfy target 7.0.32")
	}

	// Pinned: exact version (allowing MSI trailing .0 or 4th-part vendor build) satisfies; newer or older does NOT!
	if !SatisfiesTarget("7.0.32.2400", "7.0.32", true) {
		t.Fatal("7.0.32.2400 should satisfy pinned 7.0.32")
	}
	if !SatisfiesTarget("24.09.00.0", "24.09", true) {
		t.Fatal("24.09.00.0 should satisfy pinned 24.09")
	}
	if SatisfiesTarget("7.0.33.2400", "7.0.32", true) {
		t.Fatal("7.0.33.2400 must not satisfy pinned 7.0.32")
	}
	if SatisfiesTarget("1.2.1", "1.2", true) {
		t.Fatal("1.2.1 must not satisfy 2-part pinned 1.2")
	}
}
