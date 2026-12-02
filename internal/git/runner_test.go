package git

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
)

type fakeExec struct {
	results []execResult
	calls   [][]string
	dirs    []string
}

func (f *fakeExec) run(_ context.Context, dir string, args []string) (execResult, error) {
	f.calls = append(f.calls, args)
	f.dirs = append(f.dirs, dir)
	i := len(f.calls) - 1
	if i >= len(f.results) {
		i = len(f.results) - 1
	}
	return f.results[i], nil
}

func fakeRepo(f *fakeExec, delays *[]time.Duration) *Repo {
	return &Repo{root: "/root", exec: f.run, sleep: func(_ context.Context, d time.Duration) error {
		*delays = append(*delays, d)
		return nil
	}}
}

var lockFailure = execResult{ExitCode: 128, Stderr: []byte("fatal: Unable to create '/x/.git/index.lock': File exists.")}

func TestRetryLockThenSuccess(t *testing.T) {
	f := &fakeExec{results: []execResult{lockFailure, lockFailure, lockFailure, {Stdout: []byte("ok")}}}
	var delays []time.Duration
	out, err := fakeRepo(f, &delays).run(context.Background(), "status")
	if err != nil || string(out) != "ok" {
		t.Fatalf("out %q, err %v", out, err)
	}
	if len(f.calls) != 4 {
		t.Errorf("calls = %d, want 4", len(f.calls))
	}
	want := []time.Duration{20 * time.Millisecond, 40 * time.Millisecond, 80 * time.Millisecond}
	if !reflect.DeepEqual(delays, want) {
		t.Errorf("delays = %v, want %v", delays, want)
	}
}

func TestRetryLockGivesUpAfterSevenTries(t *testing.T) {
	f := &fakeExec{results: []execResult{{ExitCode: 128, Stderr: []byte("error: cannot lock ref 'refs/heads/x'")}}}
	var delays []time.Duration
	_, err := fakeRepo(f, &delays).run(context.Background(), "for-each-ref")
	var gitErr *Error
	if !errors.As(err, &gitErr) || gitErr.ExitCode != 128 {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 7 || len(delays) != 6 {
		t.Errorf("calls = %d, delays = %v", len(f.calls), delays)
	}
	if delays[5] != 640*time.Millisecond {
		t.Errorf("last delay = %v", delays[5])
	}
}

func TestNoRetryOtherFailure(t *testing.T) {
	f := &fakeExec{results: []execResult{{ExitCode: 128, Stderr: []byte("fatal: bad object")}}}
	var delays []time.Duration
	_, err := fakeRepo(f, &delays).run(context.Background(), "show")
	var gitErr *Error
	if !errors.As(err, &gitErr) || gitErr.FirstLine() != "fatal: bad object" {
		t.Fatalf("err = %v", err)
	}
	if len(f.calls) != 1 {
		t.Errorf("calls = %d, want 1", len(f.calls))
	}
}

func TestRunnerFixedOptionsAndDir(t *testing.T) {
	f := &fakeExec{results: []execResult{{}}}
	var delays []time.Duration
	if _, err := fakeRepo(f, &delays).run(context.Background(), "status"); err != nil {
		t.Fatal(err)
	}
	got := strings.Join(f.calls[0], " ")
	want := "-c core.quotePath=false -c color.ui=false -c diff.noprefix=false -c diff.mnemonicPrefix=false status"
	if got != want {
		t.Errorf("args = %q", got)
	}
	if f.dirs[0] != "/root" {
		t.Errorf("dir = %q", f.dirs[0])
	}
}

func TestRetryStopsWhenContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	_, err := retryLocked(ctx, sleepContext, func() (execResult, error) {
		calls++
		cancel()
		return lockFailure, nil
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Errorf("err = %v, calls = %d", err, calls)
	}
}
