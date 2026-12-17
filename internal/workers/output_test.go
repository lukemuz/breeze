package workers

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestVerboseWorkerDrainsStderr(t *testing.T) {
	if os.Getenv("BREEZE_TEST_STDERR") == "1" {
		_, _ = os.Stderr.WriteString(strings.Repeat("x", 2<<20))
		os.Exit(0)
	}
	t.Setenv("BREEZE_TEST_STDERR", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err = defaultRunner(ctx, exe, []string{"-test.run=^TestVerboseWorkerDrainsStderr$"}, t.TempDir(), nil); err != nil {
		t.Fatal(err)
	}
}
