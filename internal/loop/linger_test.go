package loop_test

import (
	"context"
	"os"
	"os/exec"
	"runtime"
	"testing"
	"time"

	"github.com/GregWilliamBryant/fireplace/internal/event"
)

const (
	lingerTest = "FP_TEST_LINGER"
	lingerFor  = 20 * time.Second
)

// linger starts a child that outlives the fake claude and holds its output
// open, as a command claude was running might.
func linger() {
	child := exec.Command(os.Args[0])
	child.Env = append(os.Environ(), lingerTest+"=1")
	child.Stdout, child.Stderr = os.Stdout, os.Stderr
	if err := child.Start(); err != nil {
		os.Exit(5)
	}
}

func TestInterruptDoesNotWaitForWhatClaudeLeftRunning(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("claude is not asked to stop")
	}
	r := prepare(t, "leaves-child", 5)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	r.observe = func(e event.Event) {
		if s, ok := e.(event.StatusChanged); ok && s.State == "hanging" {
			cancel()
		}
	}
	started := time.Now()
	if _, err := r.engine.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(started); took >= lingerFor*3/4 {
		t.Errorf("the run waited for the child: %s", took)
	}
}
