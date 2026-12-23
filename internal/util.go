package internal

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"os/exec"
)

func runCommand(program string, args []string) error {
	slog.Debug("Running command", "program", program, "args", args)

	cmd := exec.Command(program, args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr

	return cmd.Run()
}

// maxCapturedCommandOutputBytes bounds the memory retained for each output
// stream. This is large enough to retain at least 500 Unicode code points,
// which is the maximum shown in a notification or log entry.
const maxCapturedCommandOutputBytes = 2048

type boundedOutputBuffer struct {
	buffer    bytes.Buffer
	truncated bool
}

func (b *boundedOutputBuffer) Write(p []byte) (int, error) {
	remaining := maxCapturedCommandOutputBytes - b.buffer.Len()
	if remaining > 0 {
		if len(p) < remaining {
			remaining = len(p)
		}
		_, _ = b.buffer.Write(p[:remaining])
	}
	if len(p) > remaining {
		b.truncated = true
	}
	// Always report the full input as consumed so capture limits never stop
	// the child process or prevent the full stream from being forwarded.
	return len(p), nil
}

// runCommandCapture behaves like runCommand but additionally returns the
// combined stdout and stderr output of the command. Captured memory is bounded
// per stream while all output continues to be forwarded. Since os/exec copies
// the streams independently, the captured output is stdout followed by stderr.
func runCommandCapture(program string, args []string) (string, bool, error) {
	slog.Debug("Running command (captured)", "program", program, "args", args)

	var stdout, stderr boundedOutputBuffer
	cmd := exec.Command(program, args...)
	cmd.Stdout = io.MultiWriter(os.Stdout, &stdout)
	cmd.Stderr = io.MultiWriter(os.Stderr, &stderr)

	err := cmd.Run()
	output := string([]rune(stdout.buffer.String() + stderr.buffer.String()))
	return output, stdout.truncated || stderr.truncated, err
}
