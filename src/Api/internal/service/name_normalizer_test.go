package service

import "testing"

func TestNormalizeName(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Michael Jackson", "michael jackson"},
		{"  Michael   Jackson  ", "michael jackson"},
		{"Joséphine Baker", "josephine baker"},
		{"Pelé", "pele"},
		{"", ""},
		{"   ", ""},
	}

	for _, tc := range tests {
		actual := NormalizeName(tc.input)
		if actual != tc.expected {
			t.Errorf("NormalizeName(%q) = %q, want %q", tc.input, actual, tc.expected)
		}
	}
}
