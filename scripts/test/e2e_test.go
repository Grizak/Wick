package main

import "testing"

func TestNormalizeStdoutLineEndings(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "Windows", in: "first\r\nsecond\r\n", want: "first\nsecond\n"},
		{name: "Unix", in: "first\nsecond\n", want: "first\nsecond\n"},
		{name: "lone carriage return", in: "first\rsecond", want: "first\rsecond"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := normalizeStdout(tt.in); got != tt.want {
				t.Errorf("normalizeStdout(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}
