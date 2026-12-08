package visualization

import (
	"sort"
	"strconv"
	"sync"
	"time"
)

const (
	Started   = "module.started"
	Progress  = "module.progress"
	Completed = "module.completed"
	Failed    = "module.failed"
	Cancelled = "module.cancelled"
	eventCap  = 256
)

type Metadata struct {
	Status string `json:"status"`
}

type Event struct {
	RunID     string    `json:"runId"`
	ModuleID  string    `json:"moduleId"`
	ChainID   string    `json:"chainId"`
	Timestamp time.Time `json:"timestamp"`
	Type      string    `json:"type"`
	Metadata  Metadata  `json:"metadata"`
	Sequence  uint64    `json:"-"`
}

func NewEvent(runID, moduleID, kind, status string, at time.Time) (Event, bool) {
	chainID, ok := ChainIDForModule(moduleID)
	if !ok || runID == "" || at.IsZero() || !validStatus(kind, status) {
		return Event{}, false
	}
	return Event{
		RunID: runID, ModuleID: moduleID, ChainID: chainID,
		Timestamp: at.UTC(), Type: kind, Metadata: Metadata{Status: status},
	}, true
}

func validStatus(kind, status string) bool {
	switch kind {
	case Started, Progress:
		return status == "running"
	case Completed:
		return status == "completed"
	case Failed:
		return status == "failed"
	case Cancelled:
		return status == "cancelled"
	default:
		return false
	}
}

type Hub struct {
	mu      sync.Mutex
	next    uint64
	history []Event
	active  map[string]Event
	subs    map[uint64]chan Event
	nextSub uint64
}

func NewHub() *Hub {
	return &Hub{active: make(map[string]Event), subs: make(map[uint64]chan Event)}
}

func (h *Hub) Publish(event Event) {
	chainID, mapped := ChainIDForModule(event.ModuleID)
	if !mapped || chainID != event.ChainID || event.RunID == "" || event.Timestamp.IsZero() || !validStatus(event.Type, event.Metadata.Status) {
		return
	}
	h.mu.Lock()
	active, running := h.active[event.RunID]
	if event.Type == Started {
		if running {
			h.mu.Unlock()
			return
		}
	} else if !running || active.ModuleID != event.ModuleID {
		h.mu.Unlock()
		return
	}
	h.next++
	event.Sequence = h.next
	event.Timestamp = event.Timestamp.UTC()
	if event.Type == Started {
		h.active[event.RunID] = event
	} else if event.Type == Completed || event.Type == Failed || event.Type == Cancelled {
		delete(h.active, event.RunID)
	}
	h.history = append(h.history, event)
	if len(h.history) > eventCap {
		copy(h.history, h.history[len(h.history)-eventCap:])
		h.history = h.history[:eventCap]
	}
	for id, ch := range h.subs {
		select {
		case ch <- event:
		default:
			close(ch)
			delete(h.subs, id)
		}
	}
	h.mu.Unlock()
}

func (h *Hub) Subscribe(lastID uint64, reconnect bool) ([]Event, <-chan Event, func()) {
	h.mu.Lock()
	h.nextSub++
	id := h.nextSub
	ch := make(chan Event, 64)
	h.subs[id] = ch
	var replay []Event
	if reconnect {
		for _, event := range h.history {
			if event.Sequence > lastID {
				replay = append(replay, event)
			}
		}
	} else {
		for _, event := range h.active {
			replay = append(replay, event)
		}
		sort.Slice(replay, func(i, j int) bool { return replay[i].Sequence < replay[j].Sequence })
	}
	h.mu.Unlock()

	var once sync.Once
	stop := func() {
		once.Do(func() {
			h.mu.Lock()
			if current, ok := h.subs[id]; ok {
				delete(h.subs, id)
				close(current)
			}
			h.mu.Unlock()
		})
	}
	return replay, ch, stop
}

func ParseLastEventID(value string) (uint64, bool) {
	if value == "" {
		return 0, false
	}
	id, err := strconv.ParseUint(value, 10, 64)
	return id, err == nil
}
