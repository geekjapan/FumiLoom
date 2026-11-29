package application

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func manuscript(text string) Request {
	return Request{
		Options: Settings{From: "plaintext", To: "txt"},
		Input:   Part{Reader: strings.NewReader(text), Size: int64(len(text))},
	}
}

func testManager(t *testing.T, limits Limits) *Manager {
	t.Helper()
	m, err := NewManager(t.Context(), limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(m.root); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("working area after close: %v", err)
		}
	})
	return m
}

func finishedJob(t *testing.T, m *Manager, id string) Job {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		j, err := m.Status(id)
		if err != nil {
			t.Fatal(err)
		}
		if j.Finished != nil {
			return j
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("job did not finish")
	return Job{}
}

func TestJobArtifactLifecycle(t *testing.T) {
	m := testManager(t, Limits{})
	ctx, cancel := context.WithCancel(t.Context())
	j, err := m.Submit(ctx, manuscript("潮の町"))
	cancel()
	if err != nil || j.State != Queued {
		t.Fatalf("submit: %+v %v", j, err)
	}
	j = finishedJob(t, m, j.ID)
	if j.State != Completed || j.Artifact == nil || j.Started == nil || j.Finished == nil || j.Started.Before(j.Created) || j.Finished.Before(*j.Started) {
		t.Fatalf("completion: %+v", j)
	}
	j.Artifact.SHA256 = "changed copy"
	var expected bytes.Buffer
	if _, err = Convert(t.Context(), manuscript("潮の町"), &expected); err != nil {
		t.Fatal(err)
	}
	a, reader, err := m.Artifact(j.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	data, err := io.ReadAll(reader)
	sum := sha256.Sum256(data)
	if err != nil || !bytes.Equal(data, expected.Bytes()) || int64(len(data)) != a.Size || hex.EncodeToString(sum[:]) != a.SHA256 || a.ID != j.ID || a.Format != "txt" {
		t.Fatalf("artifact identity: %+v %v", a, err)
	}
	if err := m.Delete(j.ID); !errors.Is(err, ErrConflict) {
		t.Errorf("delete during download: %v", err)
	}
	if err := reader.Close(); err != nil {
		t.Fatal(err)
	}
	if err := m.Delete(j.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Status(j.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted job: %v", err)
	}
	if entries, err := os.ReadDir(m.root); err != nil || len(entries) != 0 {
		t.Errorf("retained working files: %d %v", len(entries), err)
	}
}

type waitingPart struct {
	ready, open chan struct{}
}

func (p waitingPart) Read([]byte) (int, error) {
	close(p.ready)
	<-p.open
	return 0, io.EOF
}

func TestJobAdmissionAndQueuedCancellation(t *testing.T) {
	m := testManager(t, Limits{Workers: 2, BudgetMiB: 256, Queue: 1, InputBytes: 4})
	gate := waitingPart{ready: make(chan struct{}), open: make(chan struct{})}
	defer close(gate.open)
	validating := manuscript("")
	validating.Input.Reader = gate
	go func() { _, _ = m.Validate(t.Context(), validating) }()
	select {
	case <-gate.ready:
	case <-time.After(5 * time.Second):
		t.Fatal("validation did not reserve slot")
	}
	j, err := m.Submit(t.Context(), manuscript("abcd"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Submit(t.Context(), manuscript("abc")); !errors.Is(err, ErrBusy) {
		t.Fatalf("queue full: %v", err)
	}
	if _, err := m.Validate(t.Context(), manuscript("x")); !errors.Is(err, ErrBusy) {
		t.Fatalf("busy slot: %v", err)
	}
	if _, _, err := m.Artifact(j.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("uncommitted artifact: %v", err)
	}
	if err := m.Cancel(j.ID); err != nil {
		t.Fatal(err)
	}
	state := finishedJob(t, m, j.ID)
	if state.State != Canceled || state.Started != nil || state.ErrorCode != "conversion-canceled" {
		t.Fatalf("canceled: %+v", state)
	}
	if _, err := m.Submit(t.Context(), manuscript("abcd")); err != nil {
		t.Fatalf("budget not reclaimed: %v", err)
	}
}

func TestJobStorageAndFailedStaging(t *testing.T) {
	m := testManager(t, Limits{ArtifactBytes: 10})
	r := manuscript("three")
	r.Input.Size--
	if _, err := m.Submit(t.Context(), r); !errors.Is(err, ErrInvalid) {
		t.Fatalf("incorrect input size: %v", err)
	}
	r = manuscript("short")
	r.Input.Size++
	if _, err := m.Submit(t.Context(), r); !errors.Is(err, ErrInvalid) {
		t.Fatalf("short input: %v", err)
	}
	j, err := m.Submit(t.Context(), manuscript(strings.Repeat("x", 100)))
	if err != nil {
		t.Fatal(err)
	}
	failed := finishedJob(t, m, j.ID)
	if failed.State != Failed || failed.Artifact != nil || failed.ErrorCode != "resource-limit" {
		t.Fatalf("failed: %+v", failed)
	}
	if entries, err := os.ReadDir(m.root); err != nil || len(entries) != 0 {
		t.Fatalf("orphan files: %d %v", len(entries), err)
	}
}

func TestJobExpirationWithArtifactLease(t *testing.T) {
	m := testManager(t, Limits{Retention: 500 * time.Millisecond})
	j, err := m.Submit(t.Context(), manuscript("紙"))
	if err != nil {
		t.Fatal(err)
	}
	j = finishedJob(t, m, j.ID)
	_, src, err := m.Artifact(j.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	time.Sleep(time.Until(j.Finished.Add(m.limits.Retention)))
	if _, err := m.Status(j.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expired status: %v", err)
	}
	if _, err := io.ReadAll(src); err != nil {
		t.Fatalf("active download: %v", err)
	}
	if err := src.Close(); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); {
		matches, err := filepath.Glob(filepath.Join(m.root, "job-*"))
		if err != nil {
			t.Fatal(err)
		}
		if len(matches) == 0 {
			return
		}
		time.Sleep(time.Millisecond * 10)
	}
	t.Fatal("expired artifact directory retained")
}

func FuzzJobState(f *testing.F) {
	f.Add([]byte{0, 1, 0, 2, 1})
	f.Add([]byte{1, 1, 2, 0})
	f.Fuzz(func(t *testing.T, ops []byte) {
		if len(ops) > 16 {
			return
		}
		m := testManager(t, Limits{MaxJobs: 8, Queue: 2, Workers: 1})
		var ids []string
		for _, op := range ops {
			if op%3 == 0 {
				j, err := m.Submit(t.Context(), manuscript("波"))
				if err == nil {
					ids = append(ids, j.ID)
				} else if !errors.Is(err, ErrBusy) {
					t.Fatal(err)
				}
			} else if len(ids) != 0 {
				id := ids[int(op)%len(ids)]
				if op%3 == 1 {
					_ = m.Cancel(id)
				} else {
					_ = m.Delete(id)
				}
			}
		}
		for _, id := range ids {
			j, err := m.Status(id)
			if errors.Is(err, ErrNotFound) {
				continue
			}
			if err != nil {
				t.Fatal(err)
			}
			if (j.State == Completed) != (j.Artifact != nil) {
				t.Fatalf("invalid artifact state: %+v", j)
			}
		}
	})
}

func TestJobStrictDiagnosticMatchesConversion(t *testing.T) {
	manager := testManager(t, Limits{})
	makeRequest := func() Request {
		r := manuscript("波［＃未対応の注記］")
		r.Options.From = "aozora"
		r.Options.Strict = true
		return r
	}
	var output bytes.Buffer
	want, directErr := Convert(t.Context(), makeRequest(), &output)
	if directErr == nil || len(want.Diagnostics) == 0 || output.Len() != 0 {
		t.Fatalf("fixture did not generate strict rejection: %v %+v", directErr, want.Diagnostics)
	}
	job, err := manager.Submit(t.Context(), makeRequest())
	if err != nil {
		t.Fatal(err)
	}
	job = finishedJob(t, manager, job.ID)
	if job.State != Failed || job.ErrorCode != "strict-warning" || job.Artifact != nil {
		t.Fatalf("strict job state: %+v", job)
	}
	page, total, err := manager.Diagnostics(job.ID, 0, 1)
	if err != nil || total != len(want.Diagnostics) || len(page) != 1 || page[0] != want.Diagnostics[0] {
		t.Fatalf("first diagnostic: %+v, count=%d, err=%v", page, total, err)
	}
	if _, _, err := manager.Diagnostics(job.ID, 0, MaxDiagnosticPage+1); !errors.Is(err, ErrInvalid) {
		t.Fatalf("oversized diagnostic page: %v", err)
	}
}

func TestManagerCloseRevokesArtifactLease(t *testing.T) {
	m := testManager(t, Limits{})
	job, err := m.Submit(t.Context(), manuscript("海"))
	if err != nil {
		t.Fatal(err)
	}
	job = finishedJob(t, m, job.ID)
	_, src, err := m.Artifact(job.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = m.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = src.Read(make([]byte, 1)); !errors.Is(err, os.ErrClosed) {
		t.Fatalf("open artifact after manager shutdown: %v", err)
	}
}

type gatedUpload struct {
	ready   chan<- struct{}
	release <-chan struct{}
	reader  io.Reader
	once    sync.Once
}

func (r *gatedUpload) Read(data []byte) (int, error) {
	r.once.Do(func() {
		r.ready <- struct{}{}
		<-r.release
	})
	return r.reader.Read(data)
}

func TestConcurrentSubmitReleasesStagedBudget(t *testing.T) {
	const attempts = 12
	m := testManager(t, Limits{Workers: 2, Queue: 3, InputBytes: 8})
	ready := make(chan struct{}, attempts)
	release := make(chan struct{})
	open := sync.OnceFunc(func() { close(release) })
	defer open()
	type outcome struct {
		job Job
		err error
	}
	results := make(chan outcome, attempts)
	for range attempts {
		go func() {
			r := manuscript("text")
			r.Input.Reader = &gatedUpload{ready: ready, release: release, reader: r.Input.Reader}
			job, err := m.Submit(t.Context(), r)
			results <- outcome{job, err}
		}()
	}
	for range 2 {
		select {
		case <-ready:
		case <-time.After(5 * time.Second):
			t.Fatal("staging did not fill input budget")
		}
	}
	for range attempts - 2 {
		select {
		case result := <-results:
			if !errors.Is(result.err, ErrBusy) {
				t.Fatalf("upload admitted without reservation: %+v", result)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("upload exceeded bounded admission window")
		}
	}
	open()
	for range 2 {
		select {
		case result := <-results:
			if result.err != nil {
				t.Fatal(result.err)
			}
			if j := finishedJob(t, m, result.job.ID); j.State != Completed {
				t.Fatalf("admitted conversion: %+v", j)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("staging did not complete")
		}
	}
	if _, err := m.Submit(t.Context(), manuscript("next")); err != nil {
		t.Fatalf("upload budget not reclaimed after completion: %v", err)
	}
}

func BenchmarkManagerPipeline(b *testing.B) {
	text := strings.Repeat("風がページをめくる。\n", 512)
	b.Run("direct", func(b *testing.B) {
		b.SetBytes(int64(len(text)))
		for range b.N {
			if _, err := Convert(b.Context(), manuscript(text), io.Discard); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("managed", func(b *testing.B) {
		manager, err := NewManager(b.Context(), Limits{Workers: 1})
		if err != nil {
			b.Fatal(err)
		}
		b.Cleanup(func() { _ = manager.Close() })
		b.SetBytes(int64(len(text)))
		for range b.N {
			job, err := manager.Submit(b.Context(), manuscript(text))
			if err != nil {
				b.Fatal(err)
			}
			manager.mu.Lock()
			record := manager.jobs[job.ID]
			for record.job.Finished == nil {
				manager.ready.Wait()
			}
			state := record.job.State
			manager.mu.Unlock()
			if state != Completed {
				b.Fatalf("job did not complete: %s", state)
			}
			if err := manager.Delete(job.ID); err != nil {
				b.Fatal(err)
			}
		}
	})
}

func TestAggregateArtifactBudgetReclaimsDeletedBook(t *testing.T) {
	const source = "風の記録"
	var expected bytes.Buffer
	if _, err := Convert(t.Context(), manuscript(source), &expected); err != nil {
		t.Fatal(err)
	}
	m := testManager(t, Limits{ArtifactBytes: int64(expected.Len())})
	submit := func() Job {
		j, err := m.Submit(t.Context(), manuscript(source))
		if err != nil {
			t.Fatal(err)
		}
		return finishedJob(t, m, j.ID)
	}
	first := submit()
	if first.State != Completed {
		t.Fatalf("first: %+v", first)
	}
	if next := submit(); next.State != Failed || next.ErrorCode != "resource-limit" || next.Artifact != nil {
		t.Fatalf("aggregate cap: %+v", next)
	}
	if err := m.Delete(first.ID); err != nil {
		t.Fatal(err)
	}
	if refill := submit(); refill.State != Completed {
		t.Fatalf("artifact budget not reclaimed: %+v", refill)
	}
}
