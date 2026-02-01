package diff

import (
	"bytes"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"strings"
)

// deltaRenderer implements the Renderer interface using the delta command
type deltaRenderer struct {
	command string
}

// newDeltaRenderer creates a new delta renderer
func newDeltaRenderer() Renderer {
	return &deltaRenderer{
		command: "delta",
	}
}

// Name returns the renderer name
func (d *deltaRenderer) Name() string {
	return "delta"
}

// RenderDiff renders a diff between before/after content using delta
func (d *deltaRenderer) RenderDiff(before, after, filename string) (string, error) {
	// Create temp files for before and after content
	beforeFile, err := os.CreateTemp("", "flatcode-diff-before-*")
	if err != nil {
		return "", fmt.Errorf("creating temp file for before content: %w", err)
	}
	defer os.Remove(beforeFile.Name())

	afterFile, err := os.CreateTemp("", "flatcode-diff-after-*")
	if err != nil {
		return "", fmt.Errorf("creating temp file for after content: %w", err)
	}
	defer os.Remove(afterFile.Name())

	// Write content to temp files
	if _, err := beforeFile.WriteString(before); err != nil {
		return "", fmt.Errorf("writing before content: %w", err)
	}
	beforeFile.Close()

	if _, err := afterFile.WriteString(after); err != nil {
		return "", fmt.Errorf("writing after content: %w", err)
	}
	afterFile.Close()

	// Execute delta with options to hide file title but keep hunk header and line numbers
	cmd := exec.Command(d.command, "--file-style=omit", beforeFile.Name(), afterFile.Name())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		// Delta may exit with non-zero for diffs, that's ok
		// Only log actual errors
		if stderr.Len() > 0 {
			slog.Error("delta stderr", "error", stderr.String())
		}
	}

	output := stdout.String()
	if output == "" {
		// Fallback to simple diff representation if delta produces no output
		return d.fallbackDiff(before, after, filename), nil
	}

	// Filter out "No newline at end of file" messages
	output = filterNoNewlineMessages(output)

	return output, nil
}

// RenderPatch renders a unified diff patch using delta
func (d *deltaRenderer) RenderPatch(patch string) (string, error) {
	if strings.TrimSpace(patch) == "" {
		return "", nil
	}

	// Execute delta with options to hide file title but keep hunk header and line numbers
	cmd := exec.Command(d.command, "--file-style=omit")
	var stdout, stderr bytes.Buffer
	cmd.Stdin = strings.NewReader(patch)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		// Delta may exit with non-zero for diffs, that's ok
		if stderr.Len() > 0 {
			slog.Error("delta stderr", "error", stderr.String())
		}
	}

	output := stdout.String()
	if output == "" {
		// Fallback to raw patch if delta produces no output
		return patch, nil
	}

	// Filter out "No newline at end of file" messages
	output = filterNoNewlineMessages(output)

	return output, nil
}

// filterNoNewlineMessages removes "No newline at end of file" messages from diff output
func filterNoNewlineMessages(diff string) string {
	// Split into lines and filter out the "No newline" messages
	lines := strings.Split(diff, "\n")
	var filtered []string
	for _, line := range lines {
		if !strings.Contains(line, "No newline at end of file") {
			filtered = append(filtered, line)
		}
	}
	return strings.Join(filtered, "\n")
}

// fallbackDiff creates a simple diff representation when delta fails
func (d *deltaRenderer) fallbackDiff(before, after, filename string) string {
	var sb strings.Builder
	sb.WriteString(fmt.Sprintf("--- %s\n", filename))
	sb.WriteString(fmt.Sprintf("+++ %s\n", filename))
	sb.WriteString("@@ Changes @@\n")

	beforeLines := strings.Split(before, "\n")
	afterLines := strings.Split(after, "\n")

	// Simple line-by-line comparison
	maxLines := len(beforeLines)
	if len(afterLines) > maxLines {
		maxLines = len(afterLines)
	}

	for i := 0; i < maxLines; i++ {
		if i < len(beforeLines) && i < len(afterLines) {
			if beforeLines[i] != afterLines[i] {
				sb.WriteString(fmt.Sprintf("-%s\n", beforeLines[i]))
				sb.WriteString(fmt.Sprintf("+%s\n", afterLines[i]))
			}
		} else if i < len(beforeLines) {
			sb.WriteString(fmt.Sprintf("-%s\n", beforeLines[i]))
		} else if i < len(afterLines) {
			sb.WriteString(fmt.Sprintf("+%s\n", afterLines[i]))
		}
	}

	return sb.String()
}
