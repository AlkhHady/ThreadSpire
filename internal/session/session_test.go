package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"threadspire/internal/module"
	"threadspire/internal/storage"
	"threadspire/internal/visualization"
)

type execFunc func(context.Context, module.Config, io.Writer, io.Writer) error

func (f execFunc) Execute(ctx context.Context, cfg module.Config, stdout, stderr io.Writer) error {
	return f(ctx, cfg, stdout, stderr)
}

func dummyModule(id string, exec module.Executor) module.Module {
	return module.Module{ID: id, Name: "Dummy", Category: "recon", Description: "Test module.", Status: module.StatusImplemented, Executor: exec}
}

func TestSessionLifecycle(t *testing.T) {
	t.Run("complete and capture logs", func(t *testing.T) {
		mgr := NewManager(nil)
		defer mgr.Close()
		mod := dummyModule("recon/ok", execFunc(func(_ context.Context, _ module.Config, stdout, stderr io.Writer) error {
			fmt.Fprintln(stdout, "stdout line")
			fmt.Fprintln(stderr, "stderr line")
			return nil
		}))
		s, err := mgr.Start(mod, module.Config{})
		if err != nil {
			t.Fatal(err)
		}
		done, err := mgr.Wait(s.ID)
		if err != nil || done.Status != StatusCompleted || done.EndTime.IsZero() {
			t.Fatalf("session = %#v, err = %v", done, err)
		}
		logs, err := mgr.Logs(s.ID)
		if err != nil || !strings.Contains(logs, "stdout line") || !strings.Contains(logs, "stderr line") {
			t.Fatalf("logs = %q, err = %v", logs, err)
		}
	})

	t.Run("failure and panic", func(t *testing.T) {
		mgr := NewManager(nil)
		defer mgr.Close()
		s1, _ := mgr.Start(dummyModule("recon/fail", execFunc(func(context.Context, module.Config, io.Writer, io.Writer) error {
			return errors.New("boom")
		})), module.Config{})
		s2, _ := mgr.Start(dummyModule("recon/panic", execFunc(func(context.Context, module.Config, io.Writer, io.Writer) error {
			panic("crash")
		})), module.Config{})
		r1, _ := mgr.Wait(s1.ID)
		r2, _ := mgr.Wait(s2.ID)
		if r1.Status != StatusFailed || r1.Error != "boom" {
			t.Fatalf("fail = %#v", r1)
		}
		if r2.Status != StatusFailed || !strings.Contains(r2.Error, "crash") {
			t.Fatalf("panic = %#v", r2)
		}
	})

	t.Run("stop and shutdown", func(t *testing.T) {
		mgr := NewManager(nil)
		entered := make(chan struct{}, 2)
		mod := dummyModule("recon/wait", execFunc(func(ctx context.Context, _ module.Config, _, _ io.Writer) error {
			entered <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}))
		s1, _ := mgr.Start(mod, module.Config{})
		s2, _ := mgr.Start(mod, module.Config{})
		<-entered
		<-entered

		stopped, err := mgr.Stop(s1.ID)
		if err != nil || stopped.Status != StatusCancelled {
			t.Fatalf("stopped = %#v, err = %v", stopped, err)
		}
		if _, err := mgr.Stop(s1.ID); err == nil {
			t.Fatal("expected error stopping finished session")
		}
		if other, ok := mgr.Get(s2.ID); !ok || other.Status != StatusRunning {
			t.Fatalf("other = %#v, %v", other, ok)
		}
		mgr.Close()
		if other, ok := mgr.Get(s2.ID); !ok || other.Status != StatusCancelled {
			t.Fatalf("after close = %#v, %v", other, ok)
		}
	})
}

func TestSessionRedactionAndCap(t *testing.T) {
	store, err := storage.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	mgr := NewManager(store)
	defer mgr.Close()

	mod := dummyModule("recon/secret", execFunc(func(_ context.Context, cfg module.Config, stdout, _ io.Writer) error {
		val := cfg.Options["TOKEN"]
		fmt.Fprint(stdout, val[:5])
		fmt.Fprintln(stdout, val[5:])
		return fmt.Errorf("rejected %s", val)
	}))
	mod.Options = []module.Option{{Name: "TOKEN", Description: "Auth token.", Type: module.OptString, Layer: module.LayerAdv, Sensitive: true}}

	s, err := mgr.Start(mod, module.Config{Options: map[string]string{"TOKEN": "test-secret-99"}})
	if err != nil {
		t.Fatal(err)
	}
	done, err := mgr.Wait(s.ID)
	if err != nil || done.Status != StatusFailed || done.ResultID == "" {
		t.Fatalf("done = %#v, err = %v", done, err)
	}
	logs, _ := mgr.Logs(s.ID)
	if strings.Contains(logs, "test-secret-99") || strings.Contains(done.Summary, "test-secret-99") || strings.Contains(done.Error, "test-secret-99") {
		t.Fatalf("secret leaked: logs=%q session=%#v", logs, done)
	}
	res, err := store.GetResult(done.ResultID)
	if err != nil || strings.Contains(res.Summary, "test-secret-99") {
		t.Fatalf("stored result = %#v, err = %v", res, err)
	}

	var buf logBuffer
	payload := make([]byte, LogLimit+1)
	if n, err := buf.Write(payload); err != nil || n != len(payload) {
		t.Fatalf("Write = %d, %v", n, err)
	}
	if !strings.Contains(buf.String(), "[output truncated]") || len(buf.String()) > LogLimit+len("\n[output truncated]\n") {
		t.Fatalf("cap failed: len=%d", len(buf.String()))
	}
}

func TestVisualizationEventsFollowSessionLifecycle(t *testing.T) {
	hub := visualization.NewHub()
	mgr := NewManager(nil)
	mgr.SetEventHub(hub)
	defer mgr.Close()
	_, stream, stop := hub.Subscribe(0, false)
	defer stop()

	entered := make(chan struct{}, 1)
	mod := module.Module{
		ID: "web-app/nikto", Name: "Web Scan", Category: "web-app", Description: "Lifecycle fixture.",
		Status: module.StatusImplemented,
		Executor: execFunc(func(ctx context.Context, _ module.Config, stdout, _ io.Writer) error {
			entered <- struct{}{}
			fmt.Fprintln(stdout, "private output must not enter the event")
			<-ctx.Done()
			return ctx.Err()
		}),
	}
	run, err := mgr.Start(mod, module.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if run.ModuleID != mod.ID || run.StartTime.IsZero() {
		t.Fatalf("started session = %#v", run)
	}
	started := <-stream
	if started.Type != visualization.Started || started.RunID != run.ID || started.ModuleID != mod.ID || started.ChainID != "04" {
		t.Fatalf("started event = %#v", started)
	}
	<-entered
	if _, err := mgr.Stop(run.ID); err != nil {
		t.Fatal(err)
	}
	select {
	case finished := <-stream:
		if finished.Type != visualization.Cancelled || finished.Metadata.Status != "cancelled" || !finished.Timestamp.After(started.Timestamp) {
			t.Fatalf("terminal event = %#v", finished)
		}
		encoded, err := json.Marshal(finished)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(encoded), "private output") {
			t.Fatalf("raw output leaked to event: %s", encoded)
		}
	case <-time.After(time.Second):
		t.Fatal("cancel event was not published")
	}

	for _, test := range []struct {
		moduleID string
		kind     string
		status   string
		fail     bool
	}{
		{moduleID: "recon/nmap", kind: visualization.Completed, status: "completed"},
		{moduleID: "cryptography/openssl", kind: visualization.Failed, status: "failed", fail: true},
	} {
		category, _, _ := strings.Cut(test.moduleID, "/")
		mod := module.Module{
			ID: test.moduleID, Name: "Lifecycle", Category: category, Description: "Lifecycle fixture.",
			Status: module.StatusImplemented,
			Executor: execFunc(func(context.Context, module.Config, io.Writer, io.Writer) error {
				if test.fail {
					return errors.New("private failure detail")
				}
				return nil
			}),
		}
		run, err := mgr.Start(mod, module.Config{})
		if err != nil {
			t.Fatal(err)
		}
		if started := <-stream; started.Type != visualization.Started || started.RunID != run.ID {
			t.Fatalf("started event = %#v", started)
		}
		if _, err := mgr.Wait(run.ID); err != nil {
			t.Fatal(err)
		}
		select {
		case finished := <-stream:
			if finished.Type != test.kind || finished.Metadata.Status != test.status {
				t.Fatalf("terminal event = %#v, want %s/%s", finished, test.kind, test.status)
			}
			encoded, err := json.Marshal(finished)
			if err != nil || strings.Contains(string(encoded), "private failure detail") {
				t.Fatalf("failure data leaked: %s, %v", encoded, err)
			}
		case <-time.After(time.Second):
			t.Fatalf("%s event was not published", test.kind)
		}
	}
}
