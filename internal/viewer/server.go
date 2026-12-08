package viewer

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"threadspire/internal/visualization"
)

//go:embed static
var staticFiles embed.FS

func Start(events *visualization.Hub) (string, func() error, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, fmt.Errorf("start local viewer: %w", err)
	}
	handler, err := newHandler(events)
	if err != nil {
		_ = listener.Close()
		return "", nil, err
	}
	server := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = server.Serve(listener) }()
	return "http://" + listener.Addr().String() + "/viewer/", func() error {
		return server.Close()
	}, nil
}

func newHandler(events *visualization.Hub) (http.Handler, error) {
	files, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return nil, fmt.Errorf("load embedded viewer: %w", err)
	}
	mux := http.NewServeMux()
	mux.Handle("/viewer/", http.StripPrefix("/viewer/", http.FileServer(http.FS(files))))
	mux.HandleFunc("/viewer", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/viewer/", http.StatusPermanentRedirect)
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		serveEvents(w, r, events)
	})
	return mux, nil
}

func serveEvents(w http.ResponseWriter, r *http.Request, hub *visualization.Hub) {
	if r.Method != http.MethodGet || hub == nil {
		http.Error(w, "event stream unavailable", http.StatusMethodNotAllowed)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		u, err := url.Parse(origin)
		if err != nil || u.Scheme != "http" || u.Host != r.Host || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
			http.Error(w, "origin not allowed", http.StatusForbidden)
			return
		}
	}
	lastValue := r.Header.Get("Last-Event-ID")
	lastID, reconnect := visualization.ParseLastEventID(lastValue)
	if lastValue != "" && !reconnect {
		http.Error(w, "invalid event cursor", http.StatusBadRequest)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming is unsupported", http.StatusInternalServerError)
		return
	}
	replay, stream, stop := hub.Subscribe(lastID, reconnect)
	defer stop()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	for _, event := range replay {
		if !writeEvent(w, flusher, event) {
			return
		}
	}
	heartbeat := time.NewTicker(20 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case event, open := <-stream:
			if !open || !writeEvent(w, flusher, event) {
				return
			}
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func writeEvent(w http.ResponseWriter, flusher http.Flusher, event visualization.Event) bool {
	data, err := json.Marshal(event)
	if err != nil {
		return false
	}
	if _, err := fmt.Fprintf(w, "id: %s\ndata: %s\n\n", strconv.FormatUint(event.Sequence, 10), data); err != nil {
		return false
	}
	flusher.Flush()
	return true
}
