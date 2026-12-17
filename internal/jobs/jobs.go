// Package jobs maintains the shell's background and stopped job table and
// provides OS-specific process-group (Unix) and Job-Object (Windows) control.
package jobs

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// State represents the execution state of a tracked job.
type State string

const (
	StateRunning State = "running"
	StateStopped State = "stopped"
	StateDone    State = "done"
)

// Job represents a backgrounded or stopped pipeline tracked by the shell.
type Job struct {
	ID       int
	Command  string
	PID      int
	PGID     int
	State    State
	ExitCode int
	DoneCh   chan struct{}
	OS       osJobData
}

// Table stores active and recently finished shell jobs in a thread-safe map.
type Table struct {
	mu     sync.Mutex
	nextID int
	order  []int
	jobs   map[int]*Job
}

// NewTable constructs an empty job Table.
func NewTable() *Table {
	return &Table{
		nextID: 1,
		jobs:   make(map[int]*Job),
	}
}

// Add inserts a new job into the table and assigns the next sequential job ID.
func (t *Table) Add(command string, pid, pgid int, state State, doneCh chan struct{}, osData osJobData) *Job {
	t.mu.Lock()
	defer t.mu.Unlock()

	id := t.nextID
	t.nextID++

	j := &Job{
		ID:      id,
		Command: command,
		PID:     pid,
		PGID:    pgid,
		State:   state,
		DoneCh:  doneCh,
		OS:      osData,
	}
	t.jobs[id] = j
	t.order = append(t.order, id)
	return j
}

// Get returns the job with the given ID, if present.
func (t *Table) Get(id int) (*Job, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	j, ok := t.jobs[id]
	return j, ok
}

// Latest returns the most recently added non-done job (preferring stopped, then running).
func (t *Table) Latest() (*Job, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()

	for i := len(t.order) - 1; i >= 0; i-- {
		if j, ok := t.jobs[t.order[i]]; ok && j.State == StateStopped {
			return j, true
		}
	}
	for i := len(t.order) - 1; i >= 0; i-- {
		if j, ok := t.jobs[t.order[i]]; ok && j.State == StateRunning {
			return j, true
		}
	}
	return nil, false
}

// ResolveSpec resolves an optional job specification ("" for latest, "%N" or "N" for ID).
func (t *Table) ResolveSpec(spec string) (*Job, error) {
	s := strings.TrimSpace(spec)
	if s == "" || s == "%+" || s == "%%" {
		j, ok := t.Latest()
		if !ok {
			return nil, fmt.Errorf("no current job")
		}
		return j, nil
	}

	s = strings.TrimPrefix(s, "%")
	id, err := strconv.Atoi(s)
	if err != nil {
		return nil, fmt.Errorf("invalid job spec %q", spec)
	}
	j, ok := t.Get(id)
	if !ok {
		return nil, fmt.Errorf("job %%%d not found", id)
	}
	return j, nil
}

// SetState updates a job's state and exit code safely.
func (t *Table) SetState(id int, state State, exitCode int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if j, ok := t.jobs[id]; ok {
		j.State = state
		j.ExitCode = exitCode
	}
}

// SetPID records the lead PID and PGID for a job once if unset, and returns a snapshot.
func (t *Table) SetPID(id, pid, pgid int) (int, int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	j, ok := t.jobs[id]
	if !ok {
		return 0, 0
	}
	if j.PID == 0 {
		j.PID = pid
	}
	if j.PGID == 0 {
		j.PGID = pgid
	}
	return j.PID, j.PGID
}

// GetSnapshot returns a value copy of job id safely.
func (t *Table) GetSnapshot(id int) (Job, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	j, ok := t.jobs[id]
	if !ok {
		return Job{}, false
	}
	return Job{
		ID:       j.ID,
		Command:  j.Command,
		PID:      j.PID,
		PGID:     j.PGID,
		State:    j.State,
		ExitCode: j.ExitCode,
	}, true
}

// List returns snapshots of all tracked jobs sorted by job ID.
func (t *Table) List() []Job {
	t.mu.Lock()
	defer t.mu.Unlock()

	out := make([]Job, 0, len(t.jobs))
	for _, j := range t.jobs {
		out = append(out, Job{
			ID:       j.ID,
			Command:  j.Command,
			PID:      j.PID,
			PGID:     j.PGID,
			State:    j.State,
			ExitCode: j.ExitCode,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].ID < out[j].ID
	})
	return out
}

// Remove deletes a job from the table.
func (t *Table) Remove(id int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.jobs, id)
}

// PruneDone removes all jobs in StateDone and returns them in ascending ID order.
func (t *Table) PruneDone() []Job {
	t.mu.Lock()
	defer t.mu.Unlock()

	var done []Job
	for id, j := range t.jobs {
		if j.State == StateDone {
			done = append(done, Job{
				ID:       j.ID,
				Command:  j.Command,
				PID:      j.PID,
				PGID:     j.PGID,
				State:    j.State,
				ExitCode: j.ExitCode,
			})
			delete(t.jobs, id)
		}
	}
	sort.Slice(done, func(i, j int) bool {
		return done[i].ID < done[j].ID
	})
	return done
}

// KillAll terminates all remaining running or stopped jobs and cleans up OS handles.
func (t *Table) KillAll() {
	t.mu.Lock()
	var active []*Job
	for _, j := range t.jobs {
		if j.State != StateDone {
			active = append(active, j)
		}
	}
	t.mu.Unlock()

	for _, j := range active {
		_ = terminateJob(j)
		t.SetState(j.ID, StateDone, 130)
	}
}
