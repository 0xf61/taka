package ui

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/0xf61/taka/cli/docker"
)

func TestPullManagerDetachedAndDeduplicated(t *testing.T) {
	pm := newPullManager()
	var runs atomic.Int32
	started := make(chan struct{})
	gate := make(chan struct{})

	pm.runner = func(ctx context.Context, dc docker.Context, target string, onLine func(string)) (string, bool, error) {
		if runs.Add(1) == 1 {
			close(started)
		}
		onLine("Pulling layer 1")
		<-gate
		onLine("Status: Downloaded newer image")
		return target, true, nil
	}

	dc := docker.Context{Name: "syberkali"}
	job1, ch1, unsub1, err := pm.startOrAttach(dc, "pwnbox")
	if err != nil {
		t.Fatalf("startOrAttach 1: %v", err)
	}
	if !job1.Running || job1.Image != "ghcr.io/0xf61/taka:pwnbox" {
		t.Fatalf("unexpected job1: %+v", job1)
	}
	<-started

	// Second attach while running should reuse the same job and not start a second runner.
	_, ch2, unsub2, err := pm.startOrAttach(dc, "ghcr.io/0xf61/taka:pwnbox")
	if err != nil {
		t.Fatalf("startOrAttach 2: %v", err)
	}
	// Simulate client 1 disconnecting (page refresh).
	unsub1()
	defer unsub2()

	if got := runs.Load(); got != 1 {
		t.Fatalf("expected 1 runner invocation, got %d", got)
	}

	// Job should still appear as running in list().
	jobs := pm.list("syberkali")
	if len(jobs) != 1 || !jobs[0].Running {
		t.Fatalf("expected 1 running job, got %+v", jobs)
	}

	close(gate)

	var final pullEvent
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev, ok := <-ch2:
			if !ok {
				goto done
			}
			final = ev
		case <-deadline:
			t.Fatal("timed out waiting for pull completion")
		}
	}
done:
	if !final.OK || !final.Updated {
		t.Fatalf("expected final OK & Updated, got %+v", final)
	}
	_ = ch1
}

func TestPullManagerFullBufferPreservesFinalEvent(t *testing.T) {
	pm := newPullManager()
	done := make(chan struct{})

	pm.runner = func(ctx context.Context, dc docker.Context, target string, onLine func(string)) (string, bool, error) {
		for i := 0; i < 80; i++ {
			onLine("layer progress")
		}
		close(done)
		return target, true, nil
	}

	_, ch, unsub, err := pm.startOrAttach(docker.Context{Name: "syberkali"}, "alpine")
	if err != nil {
		t.Fatalf("startOrAttach: %v", err)
	}
	defer unsub()

	<-done

	var final pullEvent
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev, ok := <-ch:
			if !ok {
				goto finished
			}
			final = ev
		case <-deadline:
			t.Fatal("timed out waiting for full-buffer pull completion")
		}
	}
finished:
	if !final.OK || !final.Updated {
		t.Fatalf("expected final OK & Updated after full buffer, got %+v", final)
	}
}
