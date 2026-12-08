package viewer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"threadspire/internal/module"
	"threadspire/internal/session"
	"threadspire/internal/visualization"
)

type lifecycleExec func(context.Context, module.Config, io.Writer, io.Writer) error

func (f lifecycleExec) Execute(ctx context.Context, cfg module.Config, stdout, stderr io.Writer) error {
	return f(ctx, cfg, stdout, stderr)
}

func TestViewerAssetsAreEmbedded(t *testing.T) {
	handler, err := newHandler(visualization.NewHub())
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		"/viewer/", "/viewer/viewer.js", "/viewer/models/ThreadSpire_MainRoom.glb", "/viewer/models/cat.glb",
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, path, nil))
		if recorder.Code != http.StatusOK || recorder.Body.Len() == 0 {
			t.Errorf("GET %s = %d, body bytes %d", path, recorder.Code, recorder.Body.Len())
		}
	}
}

func TestServeEventsReplaysOnlyRunningModules(t *testing.T) {
	hub := visualization.NewHub()
	started, _ := visualization.NewEvent("S000001", "recon/nmap", visualization.Started, "running", time.Now())
	hub.Publish(started)

	request := httptest.NewRequest(http.MethodGet, "/events", nil)
	request.Host = "127.0.0.1:43000"
	request.Header.Set("Origin", "http://127.0.0.1:43000")
	ctx, cancel := context.WithCancel(request.Context())
	cancel()
	request = request.WithContext(ctx)
	recorder := httptest.NewRecorder()
	serveEvents(recorder, request, hub)

	if recorder.Code != http.StatusOK || !strings.HasPrefix(recorder.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("response = %d, %q", recorder.Code, recorder.Header().Get("Content-Type"))
	}
	if !strings.Contains(recorder.Body.String(), "id: 1\ndata: ") || strings.Contains(recorder.Body.String(), "output") {
		t.Fatalf("event stream body = %q", recorder.Body.String())
	}
	line := strings.TrimPrefix(strings.Split(recorder.Body.String(), "\n")[1], "data: ")
	var got visualization.Event
	if err := json.Unmarshal([]byte(line), &got); err != nil || got.Type != visualization.Started || got.ChainID != "01" {
		t.Fatalf("event = %#v, err = %v", got, err)
	}
}

func TestServeEventsRejectsForeignOriginAndCursor(t *testing.T) {
	for _, setup := range []struct {
		name   string
		origin string
		cursor string
		want   int
	}{
		{name: "origin", origin: "http://example.test", want: http.StatusForbidden},
		{name: "cursor", origin: "http://127.0.0.1:43000", cursor: "not-a-number", want: http.StatusBadRequest},
	} {
		t.Run(setup.name, func(t *testing.T) {
			request := httptest.NewRequest(http.MethodGet, "/events", nil)
			request.Host = "127.0.0.1:43000"
			request.Header.Set("Origin", setup.origin)
			if setup.cursor != "" {
				request.Header.Set("Last-Event-ID", setup.cursor)
			}
			recorder := httptest.NewRecorder()
			serveEvents(recorder, request, visualization.NewHub())
			if recorder.Code != setup.want {
				t.Fatalf("status = %d, want %d", recorder.Code, setup.want)
			}
		})
	}
}

func TestSessionLifecycleReachesEventStream(t *testing.T) {
	hub := visualization.NewHub()
	mgr := session.NewManager(nil)
	mgr.SetEventHub(hub)
	defer mgr.Close()
	entered := make(chan struct{}, 1)
	run, err := mgr.Start(module.Module{
		ID: "privesc/pspy", Name: "PrivEsc", Category: "privesc", Description: "Event bridge fixture.",
		Status: module.StatusImplemented,
		Executor: lifecycleExec(func(ctx context.Context, _ module.Config, _, _ io.Writer) error {
			entered <- struct{}{}
			<-ctx.Done()
			return ctx.Err()
		}),
	}, module.Config{})
	if err != nil {
		t.Fatal(err)
	}
	<-entered

	started := streamResponse(t, hub, "")
	if !strings.Contains(started, `"type":"module.started"`) || !strings.Contains(started, `"chainId":"07"`) {
		t.Fatalf("start event stream = %q", started)
	}
	if _, err := mgr.Stop(run.ID); err != nil {
		t.Fatal(err)
	}
	finished := streamResponse(t, hub, "1")
	if !strings.Contains(finished, `"type":"module.cancelled"`) || !strings.Contains(finished, `"status":"cancelled"`) {
		t.Fatalf("terminal event stream = %q", finished)
	}
}

func streamResponse(t *testing.T, hub *visualization.Hub, lastID string) string {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/events", nil)
	if lastID != "" {
		request.Header.Set("Last-Event-ID", lastID)
	}
	ctx, cancel := context.WithCancel(request.Context())
	cancel()
	request = request.WithContext(ctx)
	recorder := httptest.NewRecorder()
	serveEvents(recorder, request, hub)
	if recorder.Code != http.StatusOK {
		t.Fatalf("stream status = %d", recorder.Code)
	}
	return recorder.Body.String()
}
