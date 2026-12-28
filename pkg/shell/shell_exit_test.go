package shell

import (
	"testing"
	"time"
)

func TestRunExitFuncs(t *testing.T) {
	defer func() { exitFuncs = nil }()

	called := make(chan struct{}, 1)
	block := make(chan struct{})
	defer close(block)

	OnExit(func() { <-block })
	OnExit(func() { called <- struct{}{} })

	start := time.Now()
	runExitFuncs(100 * time.Millisecond)
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("exit took too long: %v", d)
	}

	select {
	case <-called:
	default:
		t.Fatal("exit function was not called")
	}
}
