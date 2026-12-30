package gots

import (
	"os"
	"os/exec"
	"testing"
)

// TestNodeHost runs the tests of the layer that gives the runtime Deno's
// API on Node.js, under Node's test runner.
func TestNodeHost(t *testing.T) {
	t.Parallel()
	node, err := exec.LookPath("node")
	if err != nil {
		if os.Getenv("GOTS_RUNTIME") == "node" {
			t.Fatal("GOTS_RUNTIME=node, which is not installed")
		}
		t.Skip("node is not installed")
	}
	if out, err := exec.Command(node, "--no-warnings", "--test", "testdata/node/host_test.ts").CombinedOutput(); err != nil {
		t.Fatalf("node --test: %v\n%s", err, out)
	}
}
