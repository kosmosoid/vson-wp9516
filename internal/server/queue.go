package server

import (
	"crypto/rand"
	"encoding/hex"
	"sync"
	"time"

	"github.com/kosmosoid/vson-wp9516/internal/config"
	proto "github.com/kosmosoid/vson-wp9516/internal/protocol"
	"github.com/kosmosoid/vson-wp9516/internal/transport"
)

type Job struct {
	ID         string  `json:"id"`
	Title      string  `json:"title"`
	Source     string  `json:"source"`
	Status     string  `json:"status"` // queued, printing, done, error
	CreatedAt  float64 `json:"created_at"`
	StartedAt  float64 `json:"started_at,omitempty"`
	FinishedAt float64 `json:"finished_at,omitempty"`
	Progress   int     `json:"progress"`
	TotalLines int     `json:"total_lines"`
	Retries    int     `json:"retries"`
	Error      string  `json:"error,omitempty"`
}

type queueItem struct {
	job    *Job
	raw    []byte
	params transport.PrintParams
	doneCh chan struct{}
}

type PrintQueue struct {
	store   *config.Store
	mu      sync.RWMutex
	bleMu   sync.Mutex
	jobs    map[string]*Job
	order   []string
	ch      chan *queueItem
}

func NewPrintQueue(store *config.Store) *PrintQueue {
	pq := &PrintQueue{
		store: store,
		jobs:  make(map[string]*Job),
		ch:    make(chan *queueItem, 64),
	}
	go pq.worker()
	return pq
}

func newJobID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (pq *PrintQueue) Enqueue(raw []byte, title, source string, params transport.PrintParams) (*Job, <-chan struct{}) {
	if params.WidthDots <= 0 {
		params.WidthDots = proto.DefaultWidthDots
	}
	if params.Device == "" {
		params.Device = pq.store.Get().DevicePrefix
	}
	totalLines := len(raw) / (params.WidthDots / 8)
	j := &Job{
		ID:         newJobID(),
		Title:      title,
		Source:     source,
		Status:     "queued",
		CreatedAt:  float64(time.Now().UnixMilli()) / 1000.0,
		TotalLines: totalLines,
	}
	doneCh := make(chan struct{})
	item := &queueItem{job: j, raw: raw, params: params, doneCh: doneCh}

	pq.mu.Lock()
	pq.jobs[j.ID] = j
	pq.order = append(pq.order, j.ID)
	if len(pq.order) > 50 {
		old := pq.order[0]
		pq.order = pq.order[1:]
		delete(pq.jobs, old)
	}
	pq.mu.Unlock()

	pq.ch <- item
	return pq.cloneJob(j), doneCh
}

func (pq *PrintQueue) ListJobs() []Job {
	pq.mu.RLock()
	defer pq.mu.RUnlock()
	out := make([]Job, 0, len(pq.order))
	for i := len(pq.order) - 1; i >= 0; i-- {
		if j, ok := pq.jobs[pq.order[i]]; ok {
			out = append(out, *j)
		}
	}
	return out
}

func (pq *PrintQueue) GetJob(id string) (*Job, bool) {
	pq.mu.RLock()
	defer pq.mu.RUnlock()
	j, ok := pq.jobs[id]
	if !ok {
		return nil, false
	}
	cp := *j
	return &cp, true
}

func (pq *PrintQueue) cloneJob(j *Job) *Job {
	pq.mu.RLock()
	defer pq.mu.RUnlock()
	cp := *j
	return &cp
}

func (pq *PrintQueue) WithBLELock(fn func() error) error {
	pq.bleMu.Lock()
	defer pq.bleMu.Unlock()
	return fn()
}

func (pq *PrintQueue) worker() {
	for item := range pq.ch {
		pq.mu.Lock()
		item.job.Status = "printing"
		item.job.StartedAt = float64(time.Now().UnixMilli()) / 1000.0
		pq.mu.Unlock()

		var res *transport.Event
		var err error

		pq.bleMu.Lock()
		res, err = transport.PrintRaw(item.raw, item.params, func(ev transport.Event) {
			if ev.Event == "progress" {
				pq.mu.Lock()
				item.job.Progress = ev.Sent
				if ev.Total > 0 {
					item.job.TotalLines = ev.Total
				}
				pq.mu.Unlock()
			}
		})
		pq.bleMu.Unlock()

		pq.mu.Lock()
		item.job.FinishedAt = float64(time.Now().UnixMilli()) / 1000.0
		if err != nil {
			item.job.Status = "error"
			item.job.Error = err.Error()
		} else {
			item.job.Status = "done"
			item.job.Progress = item.job.TotalLines
			if res != nil {
				item.job.Retries = res.Retries
			}
		}
		pq.mu.Unlock()

		close(item.doneCh)
	}
}
