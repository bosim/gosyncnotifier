package main

import (
	"errors"
	"strings"
	"testing"
)

// TestTruncateOutput verifies the shared output cap: text within the limit
// is untouched, anything longer is cut at the limit and marked.
func TestTruncateOutput(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{name: "empty", in: "", want: ""},
		{name: "short text is untouched", in: "all good", want: "all good"},
		{name: "exactly at the limit", in: strings.Repeat("x", postOutputLimit), want: strings.Repeat("x", postOutputLimit)},
		{name: "over the limit is cut", in: strings.Repeat("x", postOutputLimit+1), want: strings.Repeat("x", postOutputLimit) + "..."},
		{name: "multibyte text is cut on rune boundaries", in: strings.Repeat("é", postOutputLimit+1), want: strings.Repeat("é", postOutputLimit) + "..."},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := truncateOutput(tt.in)
			if got != tt.want {
				t.Errorf("truncateOutput() = %q, want %q", got, tt.want)
			}
			if runes := []rune(got); len(runes) > postOutputLimit+len("...") {
				t.Errorf("length = %d runes, want at most %d", len(runes), postOutputLimit+len("..."))
			}
		})
	}
}

// TestPostFailureMessage verifies the critical notification rendered for a
// failed postcmd: error only when no output was captured, otherwise error
// plus the (trimmed, truncated) output.
func TestPostFailureMessage(t *testing.T) {
	err := errors.New("exit status 1")

	t.Run("without output", func(t *testing.T) {
		got := postFailureMessage(err, "")
		if want := "postcmd failed: exit status 1"; got != want {
			t.Errorf("postFailureMessage() = %q, want %q", got, want)
		}
	})

	t.Run("with output", func(t *testing.T) {
		got := postFailureMessage(err, "  conflict-detail \n")
		want := "postcmd failed: exit status 1\nconflict-detail"
		if got != want {
			t.Errorf("postFailureMessage() = %q, want %q", got, want)
		}
	})

	t.Run("long output is truncated", func(t *testing.T) {
		got := postFailureMessage(err, strings.Repeat("x", postOutputLimit+100))

		if !strings.HasPrefix(got, "postcmd failed: exit status 1\n") {
			t.Errorf("postFailureMessage() = %q, want the error as prefix", got)
		}
		if !strings.HasSuffix(got, "...") {
			t.Errorf("postFailureMessage() = %q, want it to end with an ellipsis marker", got)
		}
		if runes := []rune(got); len(runes) > len("postcmd failed: exit status 1\n")+postOutputLimit+len("...") {
			t.Errorf("message length = %d, want at most %d", len(runes), len("postcmd failed: exit status 1\n")+postOutputLimit+len("..."))
		}
	})
}
