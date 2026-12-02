//go:build unix

package forge

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRunStartFailure(t *testing.T) {
	tool := filepath.Join(t.TempDir(), "gh")
	if err := os.WriteFile(tool, []byte("\x00not a program\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	_, _, err := ExecRunner{}.Run(context.Background(), Request{Tool: tool, Write: true})
	var start *StartError
	if !errors.As(err, &start) {
		t.Fatalf("err = %T %v, want *StartError", err, err)
	}
	if start.Tool != tool || start.Err == nil {
		t.Errorf("start = %+v", start)
	}
	if !definiteFailure(err) || errors.Is(err, ErrUnknownResult) {
		t.Errorf("err = %v: a start failure is definite", err)
	}
	if got := unknownIfUnsure(err); got != err {
		t.Errorf("unknownIfUnsure wrapped the start error: %v", got)
	}
}

func TestDefiniteFailureKeepsUnknownErrors(t *testing.T) {
	for _, err := range []error{errors.New("signal: killed"), errors.New("run gh: broken pipe")} {
		if definiteFailure(err) {
			t.Errorf("definiteFailure(%v) = true", err)
		}
		if !errors.Is(unknownIfUnsure(err), ErrUnknownResult) {
			t.Errorf("unknownIfUnsure(%v) is not an unknown result", err)
		}
	}
}
