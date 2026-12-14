package main

import "testing"

func TestIsRelease(t *testing.T) {
	for v, want := range map[string]bool{
		"0.1.3": true, "10.20.30": true,
		"dev": false, "0.1.2-dev": false, "0.1.2-3-g79bb3c8": false, "79bb3c8": false, "0.1": false, "0.1.": false,
	} {
		if got := isRelease(v); got != want {
			t.Errorf("isRelease(%q) = %v, want %v", v, got, want)
		}
	}
}
