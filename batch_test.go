package fumiloom

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/geekjapan/FumiLoom/document"
)

func batchFile(t *testing.T, dir, name, body string, opts Options) BatchJob {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return BatchJob{Input: p, Options: opts}
}
func TestBatchIsolationAndReproduction(t *testing.T) {
	dir := t.TempDir()
	opts := Options{To: "html"}
	jobs := []BatchJob{batchFile(t, dir, "good.txt", "雪", opts), batchFile(t, dir, "bad.txt", "\xff", opts), batchFile(t, dir, "part.md", "# 港", opts)}
	var expected [][]byte
	for _, workers := range []int{1, 4} {
		out := t.TempDir()
		results, err := Batch(t.Context(), jobs, BatchOptions{OutputDir: out, Workers: workers, BudgetMiB: 512})
		if !errors.Is(err, ErrBatchJobs) || len(results) != 3 {
			t.Fatalf("result: %#v %v", results, err)
		}
		if results[1].State != "failed" || results[1].ErrorCode != "invalid-document" || results[1].DiagnosticCount == 0 || results[1].Output != "" {
			t.Fatalf("invalid input: %#v", results[1])
		}
		var got [][]byte
		for _, i := range []int{0, 2} {
			if results[i].State != "completed" {
				t.Fatal(results[i])
			}
			b, err := os.ReadFile(filepath.Join(out, results[i].Output))
			if err != nil {
				t.Fatal(err)
			}
			got = append(got, b)
		}
		if _, err := os.Stat(filepath.Join(out, "bad.html")); !os.IsNotExist(err) {
			t.Fatalf("partial output %v", err)
		}
		if expected != nil && !reflect.DeepEqual(got, expected) {
			t.Fatal("worker count changed publication")
		}
		expected = got
	}
	out := t.TempDir()
	r, err := Batch(t.Context(), jobs, BatchOptions{OutputDir: out, FailFast: true, Workers: 1})
	if !errors.Is(err, ErrBatchJobs) || r[0].State != "completed" || r[1].State != "failed" || r[2].State != "unstarted" {
		t.Fatalf("%#v %v", r, err)
	}
}

func TestBatchCancellationAndBudget(t *testing.T) {
	in, out := t.TempDir(), t.TempDir()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	entered := make(chan struct{})
	var calls atomic.Int32
	opts := Options{From: "plaintext", To: "html", Transforms: []Transform{func(ctx context.Context, d *document.Document) ([]document.Diagnostic, error) {
		if calls.Add(1) == 1 {
			close(entered)
		}
		<-ctx.Done()
		return nil, ctx.Err()
	}}}
	jobs := []BatchJob{batchFile(t, in, "a.txt", "one", opts), batchFile(t, in, "b.txt", "two", opts)}
	go func() { <-entered; cancel() }()
	r, err := Batch(ctx, jobs, BatchOptions{OutputDir: out, Workers: 8, BudgetMiB: 256})
	if !errors.Is(err, context.Canceled) || calls.Load() != 1 || r[0].State != "canceled" || r[1].State != "unstarted" {
		t.Fatalf("calls=%d %v %v", calls.Load(), r, err)
	}
	ls, err := os.ReadDir(out)
	if err != nil || len(ls) != 0 {
		t.Fatalf("staging leak: %v %v", ls, err)
	}
}

func TestBatchPreflightAndNonreplacement(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	opts := Options{To: "html"}
	a := batchFile(t, src, "A.txt", "one", opts)
	b := batchFile(t, src, "a.md", "two", opts)
	for _, jobs := range [][]BatchJob{{a, b}, {a, {Input: filepath.Join(out, "A.HTML"), Options: Options{To: "txt"}}}, {{Input: filepath.Join(src, "aUx.txt"), Options: opts}}} {
		if _, err := Batch(t.Context(), jobs, BatchOptions{OutputDir: out}); !errors.Is(err, ErrInvalidOptions) {
			t.Fatalf("accepted names: %v %v", jobs, err)
		}
	}
	if err := os.WriteFile(filepath.Join(out, "A.HTML"), []byte("prior"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Batch(t.Context(), []BatchJob{a}, BatchOptions{OutputDir: out}); !errors.Is(err, os.ErrExist) {
		t.Fatalf("collision: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(out, "A.HTML")); err != nil || string(data) != "prior" {
		t.Fatal("lost prior file")
	}
}

func TestBatchCompetingPublishers(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	jobs := []BatchJob{batchFile(t, src, "draft.md", "one", Options{To: "html"})}
	var errs [2]error
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = Batch(t.Context(), jobs, BatchOptions{OutputDir: out}) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("competition: %v", errs)
	}
	ls, err := os.ReadDir(out)
	if err != nil || len(ls) != 1 || ls[0].Name() != "draft.html" {
		t.Fatalf("bad output: %v %v", ls, err)
	}
}

func FuzzBatchState(f *testing.F) {
	f.Add([]byte{0, 1, 2, 0}, true, uint8(1))
	f.Add([]byte{1, 2, 0}, false, uint8(4))
	f.Fuzz(func(t *testing.T, in []byte, failFast bool, raw uint8) {
		if len(in) > 64 {
			return
		}
		results := make([]JobResult, len(in))
		for i := range results {
			results[i].State = "unstarted"
		}
		workers := int(raw%8) + 1
		var calls, live, peak atomic.Int32
		err := runBatchJobs(t.Context(), results, workers, failFast, func(ctx context.Context, i int) error {
			calls.Add(1)
			n := live.Add(1)
			defer live.Add(-1)
			for p := peak.Load(); p < n && !peak.CompareAndSwap(p, n); p = peak.Load() {
			}
			if in[i]%3 == 1 {
				return document.ErrInvalid
			}
			return nil
		})
		var done int
		all := true
		for i, r := range results {
			if !slices.Contains([]string{"unstarted", "failed", "canceled", "completed"}, r.State) {
				t.Fatal(r)
			}
			if r.State != "unstarted" {
				done++
			}
			if r.State != "completed" {
				all = false
			}
			if !failFast && ((in[i]%3 == 1) != (r.State == "failed") || r.State == "unstarted") {
				t.Fatal(i, r)
			}
		}
		if (err == nil) != all || int(calls.Load()) != done || peak.Load() > int32(workers) || live.Load() != 0 {
			t.Fatalf("err=%v calls=%d peak=%d done=%d", err, calls.Load(), peak.Load(), done)
		}
	})
}

func TestBatchSnapshotsInputBeforePublication(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	a := batchFile(t, src, "a.md", "# 港", Options{To: "html"})
	alias := filepath.Join(src, "later.html")
	if err := os.Symlink(filepath.Join(out, "a.html"), alias); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	b := BatchJob{Input: alias, Options: Options{From: "html", To: "txt"}}
	r, err := Batch(t.Context(), []BatchJob{a, b}, BatchOptions{OutputDir: out, Workers: 1})
	if !errors.Is(err, ErrBatchJobs) || r[0].State != "completed" || r[1].State != "failed" || r[1].Output != "" {
		t.Fatalf("%v %v", r, err)
	}
}

func TestBatchDiagnosticsBound(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	j := batchFile(t, src, "a.aozora", strings.Repeat("雪［＃未対応］\n", 150), Options{To: "html"})
	r, err := Batch(t.Context(), []BatchJob{j}, BatchOptions{OutputDir: out})
	if err != nil || r[0].DiagnosticCount != 150 || len(r[0].Diagnostics) != 128 {
		t.Fatalf("report=%v err=%v", r, err)
	}
}

func TestBatchFailFastStopsInFlight(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	started := make(chan struct{})
	slow := Options{To: "html", Transforms: []Transform{func(ctx context.Context, d *document.Document) ([]document.Diagnostic, error) {
		close(started)
		<-ctx.Done()
		return nil, ctx.Err()
	}}}
	fails := Options{To: "html", Transforms: []Transform{func(ctx context.Context, d *document.Document) ([]document.Diagnostic, error) {
		<-started
		return nil, document.ErrInvalid
	}}}
	jobs := []BatchJob{batchFile(t, src, "slow.md", "slow", slow), batchFile(t, src, "invalid.md", "invalid", fails), batchFile(t, src, "queued.md", "queued", Options{To: "html"})}
	results, err := Batch(t.Context(), jobs, BatchOptions{OutputDir: out, Workers: 2, FailFast: true})
	if !errors.Is(err, ErrBatchJobs) || len(results) != 3 || results[0].State != "canceled" || results[1].State != "failed" || results[2].State != "unstarted" {
		t.Fatalf("results=%v err=%v", results, err)
	}
	entries, err := os.ReadDir(out)
	if err != nil || len(entries) != 0 {
		t.Fatalf("temporary files remain: %v, %v", entries, err)
	}
}

func TestBatchOptionsRejectedBeforePublication(t *testing.T) {
	src, out := t.TempDir(), t.TempDir()
	valid := batchFile(t, src, "a.txt", "海", Options{To: "html"})
	for _, opts := range []Options{
		{To: "html", WritingMode: "diagonal"}, {To: "html", Language: "!"}, {To: "html", Authors: []string{" "}},
		{To: "html", Modified: "2024-00-01T00:00:00Z"}, {To: "html", Transforms: []Transform{nil}},
	} {
		jobs := []BatchJob{valid, {Input: filepath.Join(src, "missing.txt"), Options: opts}}
		report, err := Batch(t.Context(), jobs, BatchOptions{OutputDir: out})
		if !errors.Is(err, ErrInvalidOptions) || report != nil {
			t.Fatalf("options %+v: %v %v", opts, report, err)
		}
		if entries, err := os.ReadDir(out); err != nil || len(entries) != 0 {
			t.Fatalf("invalid plan committed output: %v %v", entries, err)
		}
	}
}

func TestBatchOptionErrorPriority(t *testing.T) {
	jobs := []BatchJob{batchFile(t, t.TempDir(), "note.md", "# one", Options{To: "html", Transforms: []Transform{
		func(context.Context, *document.Document) ([]document.Diagnostic, error) {
			return nil, errors.Join(ErrInvalidOptions, document.ErrInvalid)
		},
	}})}
	results, err := Batch(t.Context(), jobs, BatchOptions{OutputDir: t.TempDir()})
	if !errors.Is(err, ErrBatchJobs) || len(results) != 1 || results[0].ErrorCode != "invalid-options" {
		t.Fatalf("%v %v", results, err)
	}
}
