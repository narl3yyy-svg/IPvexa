//go:build linux || darwin

package ai

import (
	"os"
	"path/filepath"
	"testing"
)

// ONNX Runtime's usage reports to Microsoft are off before the library is even
// loaded, whether or not loading works.
func TestTelemetryOffBeforeLoad(t *testing.T) {
	os.Unsetenv("ORT_DISABLE_TELEMETRY")
	loadORT(filepath.Join(t.TempDir(), "libonnxruntime.so"))
	if v := os.Getenv("ORT_DISABLE_TELEMETRY"); v != "1" {
		t.Fatalf("ORT_DISABLE_TELEMETRY = %q, want 1", v)
	}
}
