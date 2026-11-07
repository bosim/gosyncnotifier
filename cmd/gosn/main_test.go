package main

import (
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestParseLogLevel(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		want    slog.Level
		wantErr bool
	}{
		{name: "debug", value: "debug", want: slog.LevelDebug},
		{name: "info", value: "info", want: slog.LevelInfo},
		{name: "warn", value: "warn", want: slog.LevelWarn},
		{name: "error", value: "error", want: slog.LevelError},
		{name: "case insensitive", value: "DEBUG", want: slog.LevelDebug},
		{name: "unknown level", value: "verbose", wantErr: true},
		{name: "custom level not documented by CLI", value: "debug+4", wantErr: true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseLogLevel(tt.value)
			if tt.wantErr {
				if err == nil {
					t.Fatal("parseLogLevel() error = nil, want an error")
				}
				if !strings.Contains(err.Error(), tt.value) {
					t.Errorf("error %q does not mention invalid value %q", err, tt.value)
				}
				return
			}
			if err != nil {
				t.Fatalf("parseLogLevel() error = %v", err)
			}
			if got != tt.want {
				t.Errorf("parseLogLevel() = %v, want %v", got, tt.want)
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
