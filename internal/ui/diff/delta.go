package diff

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"log/slog"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// deltaRenderer implements the Renderer interface using a persistent delta process
type deltaRenderer struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
	stderr io.ReadCloser
	mu     sync.Mutex
	closed bool
}

// newDeltaRenderer creates a new delta renderer with a persistent process
func newDeltaRenderer() (Renderer, error) {
	d := &deltaRenderer{}
	if err := d.start(); err != nil {
		return nil, err
	}
	return d, nil
}

// start initializes the persistent delta process
func (d *deltaRenderer) start() error {
	// Start delta with stdin/stdout pipes
	// --file-style=omit hides the file header
	cmd := exec.Command("delta", "--file-style=omit")

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("creating stdin pipe: %w", err)
	}

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("creating stdout pipe: %w", err)
	}

	stderr, err := cmd.StderrPipe()
	if err != nil {
		return fmt.Errorf("creating stderr pipe: %w", err)
	}

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("starting delta process: %w", err)
	}

	d.cmd = cmd
	d.stdin = stdin
	d.stdout = stdout
	d.stderr = stderr

	// Start goroutine to drain stderr
	go func() {
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			slog.Debug("delta stderr", "msg", scanner.Text())
		}
	}()

	return nil
}

// Name returns the renderer name
func (d *deltaRenderer) Name() string {
	return "delta"
}

// RenderDiff renders a diff between before/after content using the persistent delta process
func (d *deltaRenderer) RenderDiff(before, after, filename string) (string, error) {
	// Create unified diff format
	patch := createUnifiedDiff(before, after, filename)
	return d.renderPatch(patch)
}

// RenderPatch renders a unified diff patch using the persistent delta process
func (d *deltaRenderer) RenderPatch(patch string) (string, error) {
	if strings.TrimSpace(patch) == "" {
		return "", nil
	}
	return d.renderPatch(patch)
}

// renderPatch sends a patch to the persistent delta process and returns the formatted output
func (d *deltaRenderer) renderPatch(patch string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.closed {
		return "", fmt.Errorf("delta renderer is closed")
	}

	// Write the patch to delta's stdin
	if _, err := d.stdin.Write([]byte(patch)); err != nil {
		// Try to restart the process if it failed
		slog.Warn("delta process failed, attempting restart", "error", err)
		if restartErr := d.restart(); restartErr != nil {
			return "", fmt.Errorf("writing to delta stdin and restart failed: %w", err)
		}
		// Retry write after restart
		if _, err := d.stdin.Write([]byte(patch)); err != nil {
			return "", fmt.Errorf("writing to delta stdin after restart: %w", err)
		}
	}

	// Write a marker to indicate end of this diff
	marker := "\n\n___FLATCODE_DIFF_END___\n\n"
	if _, err := d.stdin.Write([]byte(marker)); err != nil {
		return "", fmt.Errorf("writing marker to delta stdin: %w", err)
	}

	// Read output until we see our marker or timeout
	var output bytes.Buffer
	reader := bufio.NewReader(d.stdout)

	done := make(chan bool)
	go func() {
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				if err != io.EOF {
					slog.Error("error reading from delta stdout", "error", err)
				}
				break
			}

			// Check for our marker
			if strings.TrimSpace(line) == "___FLATCODE_DIFF_END___" {
				break
			}

			output.WriteString(line)
		}
		done <- true
	}()

	// Wait for completion with timeout
	select {
	case <-done:
		// Success
	case <-time.After(5 * time.Second):
		return "", fmt.Errorf("timeout waiting for delta output")
	}

	result := output.String()

	// Filter out "No newline at end of file" messages
	result = filterNoNewlineMessages(result)

	if result == "" {
		return patch, nil
	}

	return result, nil
}

// restart stops and restarts the delta process
func (d *deltaRenderer) restart() error {
	// Kill the old process
	if d.cmd != nil && d.cmd.Process != nil {
		d.cmd.Process.Kill()
		d.cmd.Wait()
	}

	// Start a new one
	return d.start()
}

// Close stops the delta process
func (d *deltaRenderer) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()

	if d.closed {
		return nil
	}

	d.closed = true

	if d.stdin != nil {
		d.stdin.Close()
	}

	if d.cmd != nil && d.cmd.Process != nil {
		d.cmd.Process.Kill()
		return d.cmd.Wait()
	}

	return nil
}

// createUnifiedDiff creates a unified diff from before/after content
func createUnifiedDiff(before, after, filename string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("--- %s\n", filename))
	sb.WriteString(fmt.Sprintf("+++ %s\n", filename))

	beforeLines := strings.Split(before, "\n")
	afterLines := strings.Split(after, "\n")

	// Simple hunk header
	sb.WriteString(fmt.Sprintf("@@ -1,%d +1,%d @@\n", len(beforeLines), len(afterLines)))

	// Write removed lines
	for _, line := range beforeLines {
		if line != "" {
			sb.WriteString(fmt.Sprintf("-%s\n", line))
		}
	}

	// Write added lines
	for _, line := range afterLines {
		if line != "" {
			sb.WriteString(fmt.Sprintf("+%s\n", line))
		}
	}

	return sb.String()
}

// filterNoNewlineMessages removes "No newline at end of file" messages from diff output
func filterNoNewlineMessages(diff string) string {
	lines := strings.Split(diff, "\n")
	var filtered []string
	for _, line := range lines {
		if !strings.Contains(line, "No newline at end of file") {
			filtered = append(filtered, line)
		}
	}
	return strings.Join(filtered, "\n")
}
