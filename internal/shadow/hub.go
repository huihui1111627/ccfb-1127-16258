package shadow

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	"ferryshadow/internal/compare"
	"ferryshadow/internal/model"
	"ferryshadow/internal/store"
)

// Caller invokes the New system and reports the deployed version that served it.
type Caller func(ctx context.Context, req model.Request) (*model.Response, string, error)

type Health struct {
	QueueCapacity int   `json:"queue_capacity"`
	QueueLength   int   `json:"queue_length"`
	Submitted     int64 `json:"submitted"`
	Completed     int64 `json:"completed"`
	Dropped       int64 `json:"dropped"`
	Timeouts      int64 `json:"timeouts"`
	NewErrors     int64 `json:"new_errors"`
	Panics        int64 `json:"panics"`
	Workers       int   `json:"workers"`
	TimeoutMS     int64 `json:"timeout_ms"`
}

type Hub struct {
	store    *store.Store
	caller   Caller
	queue    chan task
	workers  int
	timeout  time.Duration
	wg       sync.WaitGroup
	inflight sync.WaitGroup

	submitted atomic.Int64
	completed atomic.Int64
	dropped   atomic.Int64
	timeouts  atomic.Int64
	errs      atomic.Int64
	panics    atomic.Int64
}

type task struct {
	req model.Request
	old *model.Response
}

type Config struct {
	Workers   int
	QueueSize int
	Timeout   time.Duration
}

func NewHub(st *store.Store, caller Caller, cfg Config) *Hub {
	if cfg.Workers <= 0 {
		cfg.Workers = 8
	}
	if cfg.QueueSize <= 0 {
		cfg.QueueSize = 65536
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 800 * time.Millisecond
	}
	h := &Hub{
		store:   st,
		caller:  caller,
		queue:   make(chan task, cfg.QueueSize),
		workers: cfg.Workers,
		timeout: cfg.Timeout,
	}
	for i := 0; i < cfg.Workers; i++ {
		h.wg.Add(1)
		go h.worker()
	}
	return h
}

// Submit is deliberately non-blocking. A full shadow queue sheds comparison
// work rather than applying back-pressure to production traffic.
func (h *Hub) Submit(req model.Request, oldResp *model.Response) {
	if h == nil {
		return
	}
	h.submitted.Add(1)
	h.inflight.Add(1)
	select {
	case h.queue <- task{req: req, old: oldResp}:
	default:
		h.inflight.Done()
		h.dropped.Add(1)
	}
}

// SubmitBlocking is for offline deterministic replay where preserving every
// generated case matters. Production request paths must use Submit.
func (h *Hub) SubmitBlocking(req model.Request, oldResp *model.Response) {
	if h == nil {
		return
	}
	h.submitted.Add(1)
	h.inflight.Add(1)
	h.queue <- task{req: req, old: oldResp}
}

// WaitDrain waits for all successfully enqueued tasks to finish without
// stopping workers. It is useful after deterministic startup replay.
func (h *Hub) WaitDrain() {
	h.inflight.Wait()
}

func (h *Hub) CloseAndWait() {
	close(h.queue)
	h.wg.Wait()
}

func (h *Hub) Health() Health {
	if h == nil {
		return Health{}
	}
	return Health{
		QueueCapacity: cap(h.queue),
		QueueLength:   len(h.queue),
		Submitted:     h.submitted.Load(),
		Completed:     h.completed.Load(),
		Dropped:       h.dropped.Load(),
		Timeouts:      h.timeouts.Load(),
		NewErrors:     h.errs.Load(),
		Panics:        h.panics.Load(),
		Workers:       h.workers,
		TimeoutMS:     h.timeout.Milliseconds(),
	}
}

func (h *Hub) worker() {
	defer h.wg.Done()
	for t := range h.queue {
		h.process(t)
		h.completed.Add(1)
		h.inflight.Done()
	}
}

func (h *Hub) process(t task) {
	defer func() {
		if r := recover(); r != nil {
			h.panics.Add(1)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), h.timeout)
	defer cancel()

	newResp, version, err := h.caller(ctx, t.req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || isTimeout(err) {
			h.timeouts.Add(1)
		} else {
			h.errs.Add(1)
		}
		return
	}
	if newResp == nil {
		h.errs.Add(1)
		return
	}

	result := compare.Compare(t.old, newResp)
	h.store.Record(store.Record{
		At:      t.req.At,
		Version: version,
		Request: t.req,
		Result:  result,
		Old:     t.old,
		New:     newResp,
	})
}

func isTimeout(err error) bool {
	type timeout interface{ Timeout() bool }
	te, ok := err.(timeout)
	return ok && te.Timeout()
}

// OnlineHandler always serves the old system. Shadow work is best-effort.
type OnlineHandler struct {
	Old interface {
		Handle(model.Request) *model.Response
	}
	Hub *Hub
}

func (h OnlineHandler) Handle(req model.Request) *model.Response {
	resp := h.Old.Handle(req)
	h.Hub.Submit(req, resp)
	return resp
}
