package application

import (
	"errors"
	"testing"
	"time"
)

// Enumerate words in length order so the first failing schedule is minimal.
// F = finalize, C = Cancel, A = Artifact (including immediate reader close).
func TestCommitSchedules(t *testing.T) {
	count := 0
	for length := 1; length <= 5; length++ {
		var visit func(string, int, int, int)
		visit = func(word string, f, c, a int) {
			if len(word) == length {
				if f == 1 {
					count++
					if !t.Run(word, func(t *testing.T) { checkSchedule(t, word) }) {
						t.FailNow()
					}
				}
				return
			}
			if f == 0 {
				visit(word+"F", 1, c, a)
			}
			if c < 2 {
				visit(word+"C", f, c+1, a)
			}
			if a < 2 {
				visit(word+"A", f, c, a+1)
			}
		}
		visit("", 0, 0, 0)
	}
	if count != 71 {
		t.Fatalf("checked %d schedules, want 71", count)
	}
}

func checkSchedule(t *testing.T, word string) {
	m := testManager(t, Limits{Workers: 1})
	ready, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	// Submit and worker synchronize through m.mu before the first probe.
	m.commitProbe = func(finished bool) {
		if finished {
			close(done)
			return
		}
		close(ready)
		<-resume
	}
	release := func() { close(resume) }
	defer func() {
		if release != nil {
			release()
		}
	}()
	job, err := m.Submit(t.Context(), manuscript("波"))
	if err != nil {
		t.Fatal(err)
	}
	wait := func(ch <-chan struct{}) {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			t.Fatal("worker missed schedule boundary")
		}
	}
	wait(ready)
	canceled, finalized := false, false
	for i, action := range word {
		prefix := word[:i+1]
		switch action {
		case 'F':
			release()
			release = nil
			wait(done)
			finalized = true
		case 'C':
			err := m.Cancel(job.ID)
			if finalized && !canceled {
				if !errors.Is(err, ErrConflict) {
					t.Fatalf("%s: late Cancel = %v, want conflict", prefix, err)
				}
			} else {
				if err != nil {
					t.Fatalf("%s: Cancel: %v", prefix, err)
				}
				canceled = true
			}
		case 'A':
			_, r, err := m.Artifact(job.ID)
			if r != nil {
				if e := r.Close(); e != nil {
					t.Fatal(e)
				}
			}
			if finalized && !canceled {
				if err != nil || r == nil {
					t.Fatalf("%s: completed artifact unavailable: %v", prefix, err)
				}
			} else if !errors.Is(err, ErrNotFound) || r != nil {
				t.Fatalf("%s: expected no reader and ErrNotFound, got %v", prefix, err)
			}
		}
		want := Running
		if finalized {
			want = Completed
			if canceled {
				want = Canceled
			}
		}
		got, err := m.Status(job.ID)
		if err != nil || got.State != want || (got.Artifact != nil) != (want == Completed) {
			t.Fatalf("%s: want %s, got %s (artifact=%t, error=%v)", prefix, want, got.State, got.Artifact != nil, err)
		}
	}
}
