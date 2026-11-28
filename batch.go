// Batch converts regular files in a bounded worker pool.
package fumiloom

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/fileio"
	"github.com/geekjapan/FumiLoom/internal/grapheme"
)

const (
	MaxBatchJobs        = 1024
	maxDirectoryEntries = 65536
	jobReservationMiB   = 256
	maxBatchDiagnostics = 128
)

type BatchJob struct {
	Input   string
	Options Options
}

type BatchOptions struct {
	OutputDir        string
	InputDir         string // Direct regular files only. Mutually exclusive with explicit jobs.
	DirectoryOptions Options
	Workers          int // Zero selects 1, maximum 8.
	BudgetMiB        int // Zero selects 512. Admission estimate, not an OS memory limit.
	FailFast         bool
}

type JobResult struct {
	Input           string                `json:"input"`
	From            string                `json:"from"`
	To              string                `json:"to"`
	Output          string                `json:"output,omitempty"` // Relative name, present only after publication.
	State           string                `json:"state"`            // completed, failed, canceled or unstarted.
	ErrorCode       string                `json:"error_code,omitempty"`
	Diagnostics     []document.Diagnostic `json:"diagnostics,omitempty"`
	DiagnosticCount int                   `json:"diagnostic_count"`
	ElapsedNS       int64                 `json:"elapsed_ns"`
}

var ErrBatchJobs = errors.New("one or more batch jobs did not complete")

var batchExtensions = map[string]string{
	".txt": "plaintext", ".aozora": "aozora", ".md": "markdown", ".markdown": "markdown",
	".htm": "html", ".html": "html", ".xhtml": "xhtml", ".json": "json", ".zip": "zip", ".cbz": "cbz",
}

// foldName picks the least scalar in each Unicode simple-fold cycle so
// concurrent batches targeting case variants publish to the same OS name.
func foldName(s string) string {
	return strings.Map(func(r rune) rune {
		m := r
		for c := unicode.SimpleFold(r); c != r; c = unicode.SimpleFold(c) {
			m = min(m, c)
		}
		return unicode.ToLower(m)
	}, s)
}

func scanBatchDir(ctx context.Context, root *os.Root, visit func(os.DirEntry) error) error {
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	count := 0
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		items, err := dir.ReadDir(128)
		count += len(items)
		if count > maxDirectoryEntries {
			return fmt.Errorf("%w: too many directory entries", ErrInvalidOptions)
		}
		for _, item := range items {
			if err := visit(item); err != nil {
				return err
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

// Batch returns results in input order (filename order for discovery). Plan
// errors occur before any file is written. A non-nil report survives job failures.
// Callers sharing transforms or resolvers between jobs must provide concurrent-safe implementations.
func Batch(ctx context.Context, jobs []BatchJob, cfg BatchOptions) ([]JobResult, error) {
	if cfg.Workers == 0 {
		cfg.Workers = 1
	}
	if cfg.BudgetMiB == 0 {
		cfg.BudgetMiB = 512
	}
	if cfg.Workers < 1 || cfg.Workers > 8 || cfg.BudgetMiB < jobReservationMiB || cfg.BudgetMiB > 2048 || cfg.OutputDir == "" || len(jobs) > MaxBatchJobs {
		return nil, fmt.Errorf("%w: invalid batch limits or output directory", ErrInvalidOptions)
	}
	if err := ctx.Err(); err != nil && cfg.InputDir != "" {
		return nil, err
	}
	var inputRoot *os.Root
	if cfg.InputDir != "" {
		if len(jobs) != 0 {
			return nil, fmt.Errorf("%w: choose files or an input directory", ErrInvalidOptions)
		}
		var err error
		inputRoot, err = os.OpenRoot(cfg.InputDir)
		if err != nil {
			return nil, err
		}
		defer inputRoot.Close()
		err = scanBatchDir(ctx, inputRoot, func(item os.DirEntry) error {
			if !item.Type().IsRegular() || batchExtensions[strings.ToLower(filepath.Ext(item.Name()))] == "" {
				return nil
			}
			if len(jobs) >= MaxBatchJobs {
				return fmt.Errorf("%w: too many jobs", ErrInvalidOptions)
			}
			jobs = append(jobs, BatchJob{Input: item.Name(), Options: cfg.DirectoryOptions})
			return nil
		})
		if err != nil {
			return nil, err
		}
		slices.SortFunc(jobs, func(a, b BatchJob) int { return strings.Compare(a.Input, b.Input) })
	} else {
		jobs = slices.Clone(jobs)
	}
	if len(jobs) == 0 {
		return nil, fmt.Errorf("%w: no input files", ErrInvalidOptions)
	}
	out, err := os.OpenRoot(cfg.OutputDir)
	if err != nil {
		return nil, err
	}
	defer out.Close()
	results := make([]JobResult, len(jobs))
	names := make([]string, len(jobs))
	destinations := make(map[string]bool, len(jobs))
	for i := range jobs {
		j := &jobs[i]
		base := filepath.Base(j.Input)
		if err := document.ValidateResourcePath(base); err != nil || !grapheme.SafeNFCName(base) {
			return nil, fmt.Errorf("%w: invalid portable input filename at job %d", ErrInvalidOptions, i)
		}
		ext := filepath.Ext(base)
		if j.Options.From == "" {
			j.Options.From = batchExtensions[strings.ToLower(ext)]
		}
		if j.Options.To == "" {
			return nil, fmt.Errorf("%w: missing output format at job %d", ErrInvalidOptions, i)
		}
		if err := j.Options.ValidateFormats(); err != nil {
			return nil, err
		}
		stem := strings.TrimSuffix(base, ext)
		suffix := j.Options.To
		if suffix == "markdown" {
			suffix = "md"
		}
		name := foldName(stem) + "." + suffix
		if stem == "" || document.ValidateResourcePath(name) != nil || !grapheme.SafeNFCName(name) {
			return nil, fmt.Errorf("%w: invalid output filename at job %d", ErrInvalidOptions, i)
		}
		if destinations[name] {
			return nil, fmt.Errorf("%w: colliding output %q", ErrInvalidOptions, name)
		}
		destinations[name] = true
		names[i] = name
		results[i] = JobResult{Input: j.Input, From: j.Options.From, To: j.Options.To, State: "unstarted"}
	}
	// A missing input must never become readable through another job's output.
	outInfo, err := out.Stat(".")
	if err != nil {
		return nil, err
	}
	type snapshot struct {
		info os.FileInfo
		err  error
	}
	inputs := make([]snapshot, len(jobs))
	for i, j := range jobs {
		var parent os.FileInfo
		if inputRoot != nil {
			parent, err = inputRoot.Stat(".")
			inputs[i].info, inputs[i].err = inputRoot.Lstat(j.Input)
		} else {
			parent, err = os.Stat(filepath.Dir(j.Input))
			inputs[i].info, inputs[i].err = os.Stat(j.Input)
		}
		if err == nil && os.SameFile(outInfo, parent) && destinations[foldName(filepath.Base(j.Input))] {
			return nil, fmt.Errorf("%w: output conflicts with an input", ErrInvalidOptions)
		}
	}
	if err := ctx.Err(); err != nil {
		return results, err
	}
	// Check each existing spelling, including aliases on case-sensitive filesystems.
	if err := scanBatchDir(ctx, out, func(e os.DirEntry) error {
		if destinations[foldName(e.Name())] {
			return fmt.Errorf("%w: destination already exists", os.ErrExist)
		}
		return nil
	}); err != nil {
		if ctx.Err() != nil {
			return results, ctx.Err()
		}
		return nil, err
	}

	workers := min(cfg.Workers, cfg.BudgetMiB/jobReservationMiB, len(jobs))
	err = runBatchJobs(ctx, results, workers, cfg.FailFast, func(ctx context.Context, i int) error {
		if inputs[i].err != nil {
			return inputs[i].err
		}
		f, err := fileio.OpenSnapshot(ctx, inputRoot, jobs[i].Input, inputs[i].info)
		if err != nil {
			return err
		}
		defer f.Close()
		stop := context.AfterFunc(ctx, func() { f.Close() })
		defer stop()
		err = fileio.Write(ctx, out, names[i], func(w io.Writer) error {
			ds, err := Convert(ctx, f, w, jobs[i].Options)
			results[i].DiagnosticCount = len(ds)
			results[i].Diagnostics = slices.Clone(ds[:min(len(ds), maxBatchDiagnostics)])
			return err
		}, nil)
		if err == nil {
			results[i].Output = names[i]
		}
		return err
	})
	return results, err
}

func runBatchJobs(parent context.Context, results []JobResult, workers int, failFast bool, execute func(context.Context, int) error) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	work := make(chan int)
	var group sync.WaitGroup
	for range workers {
		group.Go(func() {
			for i := range work {
				if ctx.Err() != nil {
					return
				}
				start := time.Now()
				err := execute(ctx, i)
				r := &results[i]
				r.ElapsedNS = time.Since(start).Nanoseconds()
				switch {
				case err == nil:
					r.State = "completed"
				case ctx.Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
					r.State = "canceled"
					r.ErrorCode = "canceled"
					if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
						r.ErrorCode = "deadline-exceeded"
					}
				default:
					r.State = "failed"
					r.ErrorCode = "io-failure"
					if errors.Is(err, ErrStrictWarning) {
						r.ErrorCode = "strict-warning"
					} else if errors.Is(err, document.ErrInvalid) {
						r.ErrorCode = "invalid-document"
					} else if errors.Is(err, ErrInvalidOptions) {
						r.ErrorCode = "invalid-options"
					} else if errors.Is(err, os.ErrExist) {
						r.ErrorCode = "destination-exists"
					}
					if failFast {
						cancel()
					}
				}
			}
		})
	}
dispatch:
	for i := range results {
		select {
		case work <- i:
		case <-ctx.Done():
			break dispatch
		}
	}
	close(work)
	group.Wait()
	if err := parent.Err(); err != nil {
		return err
	}
	for _, r := range results {
		if r.State != "completed" {
			return ErrBatchJobs
		}
	}
	return nil
}
