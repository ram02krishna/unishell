package jobs

import (
	"testing"
)

func TestJobTableLifecycle(t *testing.T) {
	tbl := NewTable()

	j1 := tbl.Add("sleep 10", 101, 101, StateRunning, nil, osJobData{})
	j2 := tbl.Add("top", 102, 102, StateStopped, nil, osJobData{})
	j3 := tbl.Add("echo hi", 103, 103, StateDone, nil, osJobData{})

	if j1.ID != 1 || j2.ID != 2 || j3.ID != 3 {
		t.Fatalf("unexpected IDs: %d, %d, %d", j1.ID, j2.ID, j3.ID)
	}

	// Latest prefers stopped over running/done.
	latest, ok := tbl.Latest()
	if !ok || latest.ID != j2.ID {
		t.Fatalf("Latest = (%v, %v), want job 2", latest, ok)
	}

	// ResolveSpec supports empty, %N, and N.
	for _, spec := range []string{"", "%+", "%%"} {
		resolved, err := tbl.ResolveSpec(spec)
		if err != nil || resolved.ID != 2 {
			t.Fatalf("ResolveSpec(%q) = (%v, %v), want ID 2", spec, resolved, err)
		}
	}
	for _, spec := range []string{"1", "%1"} {
		resolved, err := tbl.ResolveSpec(spec)
		if err != nil || resolved.ID != 1 {
			t.Fatalf("ResolveSpec(%q) = (%v, %v), want ID 1", spec, resolved, err)
		}
	}
	if _, err := tbl.ResolveSpec("99"); err == nil {
		t.Fatal("expected error for missing job 99")
	}
	if _, err := tbl.ResolveSpec("abc"); err == nil {
		t.Fatal("expected error for invalid job spec")
	}

	// List returns sorted jobs.
	list := tbl.List()
	if len(list) != 3 || list[0].ID != 1 || list[1].ID != 2 || list[2].ID != 3 {
		t.Fatalf("unexpected List: %#v", list)
	}

	// Update state and prune done jobs.
	tbl.SetState(1, StateDone, 0)
	pruned := tbl.PruneDone()
	if len(pruned) != 2 || pruned[0].ID != 1 || pruned[1].ID != 3 {
		t.Fatalf("PruneDone = %#v, want jobs 1 and 3", pruned)
	}
	remaining := tbl.List()
	if len(remaining) != 1 || remaining[0].ID != 2 {
		t.Fatalf("remaining = %#v, want only job 2", remaining)
	}

	tbl.Remove(2)
	if _, ok := tbl.Latest(); ok {
		t.Fatal("expected no latest job after removing all")
	}
}
