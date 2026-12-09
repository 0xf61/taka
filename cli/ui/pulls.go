package ui

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/0xf61/taka/cli/docker"
)

type pullJob struct {
	Key        string `json:"-"`
	Context    string `json:"context"`
	Image      string `json:"image"`
	Running    bool   `json:"running"`
	Updated    bool   `json:"updated"`
	Line       string `json:"line,omitempty"`
	Error      string `json:"error,omitempty"`
	StartedAt  int64  `json:"started_at"`
	FinishedAt int64  `json:"finished_at,omitempty"`
}

type pullEvent struct {
	Line    string `json:"line,omitempty"`
	OK      bool   `json:"ok,omitempty"`
	Image   string `json:"image,omitempty"`
	Updated bool   `json:"updated,omitempty"`
	Error   string `json:"error,omitempty"`
}

type pullRunner func(ctx context.Context, dc docker.Context, target string, onLine func(string)) (string, bool, error)

type pullManager struct {
	mu     sync.Mutex
	jobs   map[string]*pullJob
	subs   map[string][]chan pullEvent
	runner pullRunner
}

func newPullManager() *pullManager {
	return &pullManager{
		jobs:   make(map[string]*pullJob),
		subs:   make(map[string][]chan pullEvent),
		runner: docker.PullImageStream,
	}
}

func pullJobKey(ctxName, imgRef string) string {
	return ctxName + "\x00" + imgRef
}

func (m *pullManager) startOrAttach(dc docker.Context, target string) (*pullJob, <-chan pullEvent, func(), error) {
	imgRef, _, err := docker.ResolveImage(target)
	if err != nil {
		return nil, nil, nil, err
	}
	key := pullJobKey(dc.Name, imgRef)

	m.mu.Lock()
	job, exists := m.jobs[key]
	ch := make(chan pullEvent, 64)
	if exists && job.Running {
		if job.Line != "" {
			ch <- pullEvent{Line: job.Line}
		}
		m.subs[key] = append(m.subs[key], ch)
		snapshot := *job
		m.mu.Unlock()
		return &snapshot, ch, func() { m.unsub(key, ch) }, nil
	}

	job = &pullJob{
		Key:       key,
		Context:   dc.Name,
		Image:     imgRef,
		Running:   true,
		Line:      "Starting docker pull...",
		StartedAt: time.Now().UnixMilli(),
	}
	m.jobs[key] = job
	m.subs[key] = append(m.subs[key], ch)
	snapshot := *job
	runner := m.runner
	m.mu.Unlock()

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()

		_, updated, pullErr := runner(ctx, dc, imgRef, func(line string) {
			m.mu.Lock()
			if cur, ok := m.jobs[key]; ok {
				cur.Line = line
			}
			subs := append([]chan pullEvent(nil), m.subs[key]...)
			m.mu.Unlock()
			for _, sub := range subs {
				select {
				case sub <- pullEvent{Line: line}:
				default:
				}
			}
		})

		m.mu.Lock()
		if cur, ok := m.jobs[key]; ok {
			cur.Running = false
			cur.FinishedAt = time.Now().UnixMilli()
			cur.Updated = updated
			if pullErr != nil {
				cur.Error = pullErr.Error()
			}
		}
		subs := m.subs[key]
		delete(m.subs, key)
		m.mu.Unlock()

		var finalEv pullEvent
		if pullErr != nil {
			finalEv = pullEvent{Error: pullErr.Error()}
		} else {
			finalEv = pullEvent{OK: true, Image: imgRef, Updated: updated}
		}
		for _, sub := range subs {
			select {
			case sub <- finalEv:
			default:
				select {
				case <-sub:
				default:
				}
				select {
				case sub <- finalEv:
				default:
				}
			}
			close(sub)
		}
	}()

	return &snapshot, ch, func() { m.unsub(key, ch) }, nil
}

func (m *pullManager) unsub(key string, target chan pullEvent) {
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.subs[key]
	for i, ch := range list {
		if ch == target {
			m.subs[key] = append(list[:i], list[i+1:]...)
			break
		}
	}
}

func (m *pullManager) list(ctxName string) []pullJob {
	m.mu.Lock()
	defer m.mu.Unlock()
	cutoff := time.Now().Add(-60 * time.Second).UnixMilli()
	out := make([]pullJob, 0)
	for k, j := range m.jobs {
		if !j.Running && j.FinishedAt > 0 && j.FinishedAt < cutoff {
			delete(m.jobs, k)
			continue
		}
		if ctxName == "" || j.Context == ctxName {
			out = append(out, *j)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].StartedAt != out[j].StartedAt {
			return out[i].StartedAt < out[j].StartedAt
		}
		return out[i].Image < out[j].Image
	})
	return out
}
