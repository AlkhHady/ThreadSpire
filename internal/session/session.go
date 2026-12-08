package session

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"time"

	"threadspire/internal/module"
	"threadspire/internal/storage"
	"threadspire/internal/visualization"
)

const LogLimit = 256 * 1024

type Status string

const (
	StatusRunning   Status = "running"
	StatusCompleted Status = "completed"
	StatusFailed    Status = "failed"
	StatusCancelled Status = "cancelled"
)

type Session struct {
	ID             string
	ModuleID       string
	StartTime      time.Time
	EndTime        time.Time
	Status         Status
	ProcessID      int
	ExitCode       *int
	Summary        string
	Error          string
	ResultID       string
	StructuredData json.RawMessage
	RawArtifact    []byte
	ArtifactName   string
	ArtifactType   string
}

type entry struct {
	Session
	cancel context.CancelFunc
	done   chan struct{}
	logs   *logBuffer
}

type Manager struct {
	mu        sync.RWMutex
	ctx       context.Context
	cancel    context.CancelFunc
	nextID    uint64
	sessions  map[string]*entry
	closed    bool
	closeOnce sync.Once
	Store     *storage.Store
	events    *visualization.Hub
}

func (m *Manager) SetEventHub(hub *visualization.Hub) {
	m.mu.Lock()
	m.events = hub
	m.mu.Unlock()
}

func NewManager(store *storage.Store) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{
		ctx:      ctx,
		cancel:   cancel,
		sessions: make(map[string]*entry),
		Store:    store,
	}
}

func (m *Manager) Start(mod module.Module, cfg module.Config) (Session, error) {
	mod = module.Clone(mod)
	cfg = module.NormalizeConfig(mod, cfg)

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return Session{}, fmt.Errorf("session manager is closed")
	}
	m.nextID++
	id := fmt.Sprintf("S%06d", m.nextID)
	ctx, cancel := context.WithCancel(m.ctx)
	ent := &entry{
		Session: Session{ID: id, ModuleID: mod.ID, StartTime: time.Now(), Status: StatusRunning},
		cancel:  cancel,
		done:    make(chan struct{}),
		logs:    &logBuffer{},
	}
	red := newRedactor(ent.logs, module.SensitiveValues(mod, cfg))
	started := cloneSession(ent.Session)
	m.sessions[id] = ent
	events := m.events
	m.mu.Unlock()

	if event, ok := visualization.NewEvent(id, mod.ID, visualization.Started, string(StatusRunning), started.StartTime); ok && events != nil {
		events.Publish(event)
	}
	go m.run(ctx, ent, mod, cfg, red)
	return started, nil
}

func (m *Manager) run(ctx context.Context, ent *entry, mod module.Module, cfg module.Config, out *redactor) {
	var res module.Result
	func() {
		defer func() {
			if r := recover(); r != nil {
				res = module.Result{Status: module.ExecFailed, Err: fmt.Errorf("module panic: %v", r)}
			}
		}()
		res = module.Run(ctx, mod, cfg, out, out)
	}()
	if res.Err != nil {
		_, _ = fmt.Fprintf(out, "error: %v\n", res.Err)
	}
	out.Flush()

	logs := ent.logs.String()
	summary := res.Output.Summary
	if summary == "" {
		summary = summarizeOutput(logs)
	}
	errText := ""
	if res.Err != nil {
		errText = res.Err.Error()
		for _, secret := range module.SensitiveValues(mod, cfg) {
			errText = strings.ReplaceAll(errText, secret, "[redacted]")
		}
		if summary == "" {
			summary = errText
		}
	}

	status := StatusFailed
	switch res.Status {
	case module.ExecCompleted:
		status = StatusCompleted
	case module.ExecCancelled:
		status = StatusCancelled
	}

	finished := cloneSession(ent.Session)
	finished.Status = status
	finished.EndTime = time.Now()
	finished.Summary = summary
	finished.Error = errText
	finished.ProcessID = res.Output.ProcessID
	finished.ExitCode = res.Output.ExitCode
	finished.StructuredData = slices.Clone(res.Output.StructuredData)
	finished.RawArtifact = slices.Clone(res.Output.RawArtifact)
	finished.ArtifactName = res.Output.ArtifactName
	finished.ArtifactType = res.Output.ArtifactType

	if m.Store != nil {
		saved, err := m.Store.Save(storage.SessionInput{
			ID:             finished.ID,
			ModuleID:       finished.ModuleID,
			EndTime:        finished.EndTime,
			Status:         string(finished.Status),
			Summary:        finished.Summary,
			ExitCode:       finished.ExitCode,
			StructuredData: finished.StructuredData,
			Error:          finished.Error,
			RawArtifact:    finished.RawArtifact,
			ArtifactName:   finished.ArtifactName,
			ArtifactType:   finished.ArtifactType,
		}, logs)
		if err != nil {
			if finished.Error != "" {
				finished.Error += "; "
			}
			finished.Error += "result storage: " + err.Error()
		} else {
			finished.ResultID = saved.ID
		}
	}
	finished.RawArtifact = nil
	finished.ArtifactName = ""
	finished.ArtifactType = ""

	m.mu.Lock()
	ent.Session = finished
	ent.cancel()
	close(ent.done)
	events := m.events
	m.mu.Unlock()

	kind := visualization.Failed
	if finished.Status == StatusCompleted {
		kind = visualization.Completed
	} else if finished.Status == StatusCancelled {
		kind = visualization.Cancelled
	}
	if event, ok := visualization.NewEvent(finished.ID, finished.ModuleID, kind, string(finished.Status), finished.EndTime); ok && events != nil {
		events.Publish(event)
	}
}

func (m *Manager) List() []Session {
	m.mu.RLock()
	out := make([]Session, 0, len(m.sessions))
	for _, ent := range m.sessions {
		out = append(out, cloneSession(ent.Session))
	}
	m.mu.RUnlock()
	slices.SortFunc(out, func(a, b Session) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (m *Manager) Counts() map[Status]int {
	counts := make(map[Status]int)
	m.mu.RLock()
	for _, ent := range m.sessions {
		counts[ent.Status]++
	}
	m.mu.RUnlock()
	return counts
}

func (m *Manager) Get(id string) (Session, bool) {
	m.mu.RLock()
	ent, ok := m.sessions[id]
	if ok {
		s := cloneSession(ent.Session)
		m.mu.RUnlock()
		return s, true
	}
	m.mu.RUnlock()
	return Session{}, false
}

func (m *Manager) Wait(id string) (Session, error) {
	ent, ok := m.lookup(id)
	if !ok {
		return Session{}, fmt.Errorf("session %q not found", id)
	}
	<-ent.done
	return cloneSession(ent.Session), nil
}

func (m *Manager) Logs(id string) (string, error) {
	ent, ok := m.lookup(id)
	if !ok {
		return "", fmt.Errorf("session %q not found", id)
	}
	return ent.logs.String(), nil
}

func (m *Manager) Stop(id string) (Session, error) {
	ent, ok := m.lookup(id)
	if !ok {
		return Session{}, fmt.Errorf("session %q not found", id)
	}
	m.mu.RLock()
	running := ent.Status == StatusRunning
	m.mu.RUnlock()
	if !running {
		return Session{}, fmt.Errorf("session %q is not running", id)
	}
	ent.cancel()
	<-ent.done
	return cloneSession(ent.Session), nil
}

func (m *Manager) Close() {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		entries := make([]*entry, 0, len(m.sessions))
		for _, ent := range m.sessions {
			entries = append(entries, ent)
		}
		m.mu.Unlock()
		m.cancel()
		for _, ent := range entries {
			ent.cancel()
		}
		for _, ent := range entries {
			<-ent.done
		}
	})
}

func (m *Manager) lookup(id string) (*entry, bool) {
	m.mu.RLock()
	ent, ok := m.sessions[id]
	m.mu.RUnlock()
	return ent, ok
}

func cloneSession(s Session) Session {
	s.StructuredData = slices.Clone(s.StructuredData)
	s.RawArtifact = slices.Clone(s.RawArtifact)
	if s.ExitCode != nil {
		c := *s.ExitCode
		s.ExitCode = &c
	}
	return s
}

func summarizeOutput(logs string) string {
	for _, line := range strings.Split(logs, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || line == "[output truncated]" {
			continue
		}
		runes := []rune(line)
		if len(runes) > 160 {
			return string(runes[:157]) + "..."
		}
		return line
	}
	return ""
}

type logBuffer struct {
	mu        sync.Mutex
	buf       bytes.Buffer
	truncated bool
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	rem := LogLimit - l.buf.Len()
	if rem > 0 {
		if len(p) > rem {
			_, _ = l.buf.Write(p[:rem])
			l.truncated = true
		} else {
			_, _ = l.buf.Write(p)
		}
	} else if len(p) != 0 {
		l.truncated = true
	}
	return len(p), nil
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := l.buf.String()
	if l.truncated {
		out += "\n[output truncated]\n"
	}
	return out
}

type redactor struct {
	mu      sync.Mutex
	output  io.Writer
	secrets [][]byte
	pending []byte
	maxLen  int
}

func newRedactor(output io.Writer, secrets []string) *redactor {
	filtered := make([][]byte, 0, len(secrets))
	maxLen := 1
	for _, s := range secrets {
		if s == "" {
			continue
		}
		filtered = append(filtered, []byte(s))
		if len(s) > maxLen {
			maxLen = len(s)
		}
	}
	slices.SortFunc(filtered, func(a, b []byte) int { return len(b) - len(a) })
	return &redactor{output: output, secrets: filtered, maxLen: maxLen}
}

func (w *redactor) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	total := len(p)
	const chunk = 32 * 1024
	for len(p) > 0 {
		n := min(len(p), chunk)
		w.pending = append(w.pending, p[:n]...)
		p = p[n:]
		w.flushPrefix(false)
	}
	return total, nil
}

func (w *redactor) flushPrefix(final bool) {
	limit := len(w.pending)
	if !final {
		limit -= w.maxLen - 1
		if limit <= 0 {
			return
		}
	}
	var clean []byte
	i := 0
	for i < limit {
		matched := 0
		for _, sec := range w.secrets {
			if len(w.pending)-i >= len(sec) && bytes.Equal(w.pending[i:i+len(sec)], sec) {
				matched = len(sec)
				break
			}
		}
		if matched > 0 {
			clean = append(clean, "[redacted]"...)
			i += matched
		} else {
			clean = append(clean, w.pending[i])
			i++
		}
	}
	_, _ = w.output.Write(clean)
	w.pending = append(w.pending[:0], w.pending[i:]...)
}

func (w *redactor) Flush() {
	w.mu.Lock()
	w.flushPrefix(true)
	w.mu.Unlock()
}
