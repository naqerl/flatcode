package diff

import (
	"testing"
)

func TestDeltaRenderer_RenderDiff(t *testing.T) {
	renderer, err := New("delta")
	if err != nil {
		t.Skipf("Delta not available: %v", err)
	}

	if renderer.Name() != "delta" {
		t.Errorf("Expected renderer name 'delta', got '%s'", renderer.Name())
	}

	before := "line1\nline2\nline3\n"
	after := "line1\nmodified line2\nline3\nline4\n"

	result, err := renderer.RenderDiff(before, after, "test.txt")
	if err != nil {
		t.Errorf("RenderDiff failed: %v", err)
	}

	if result == "" {
		t.Error("Expected non-empty result")
	}

	// Check that delta formatted output is non-empty
	// Delta outputs ANSI color codes, so we just verify we got output
	if result == "" {
		t.Error("Expected result to be non-empty")
	}
}

func TestDeltaRenderer_RenderPatch(t *testing.T) {
	renderer, err := New("delta")
	if err != nil {
		t.Skipf("Delta not available: %v", err)
	}

	patch := `--- a/test.txt
+++ b/test.txt
@@ -1,3 +1,3 @@
 line1
-line2
+modified line2
 line3
`

	result, err := renderer.RenderPatch(patch)
	if err != nil {
		t.Errorf("RenderPatch failed: %v", err)
	}

	if result == "" {
		t.Error("Expected non-empty result")
	}
}

func TestDeltaRenderer_RenderDiff_Empty(t *testing.T) {
	renderer, err := New("delta")
	if err != nil {
		t.Skipf("Delta not available: %v", err)
	}

	// Test with empty content
	result, err := renderer.RenderDiff("", "", "empty.txt")
	if err != nil {
		t.Errorf("RenderDiff failed: %v", err)
	}

	// Empty diff should return empty or a simple message
	_ = result
}

func TestDeltaRenderer_RenderPatch_Empty(t *testing.T) {
	renderer, err := New("delta")
	if err != nil {
		t.Skipf("Delta not available: %v", err)
	}

	// Test with empty patch
	result, err := renderer.RenderPatch("")
	if err != nil {
		t.Errorf("RenderPatch failed: %v", err)
	}

	if result != "" {
		t.Error("Expected empty result for empty patch")
	}
}
