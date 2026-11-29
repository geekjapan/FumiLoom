package application

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	fumiloom "github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/internal/contextio"
)

var (
	ErrBusy     = errors.New("job admission capacity reached")
	ErrNotFound = errors.New("job or artifact unavailable")
	ErrConflict = errors.New("job or artifact is in use")
	ErrClosed   = errors.New("job manager closed")
)

const (
	jobMiB               = 256
	maxStoredDiagnostics = 512
	MaxDiagnosticPage    = 100
)

// Limits bounds a single manager. BudgetMiB is an admission estimate.
type Limits struct {
	Workers, BudgetMiB, Queue, MaxJobs          int
	InputBytes, ArtifactBytes, MaxArtifactBytes int64
	Retention, Timeout                          time.Duration
}

type State string

const (
	Queued    State = "queued"
	Running   State = "running"
	Completed State = "completed"
	Failed    State = "failed"
	Canceled  State = "canceled"
)

type Artifact struct {
	ID     string `json:"id"`
	Format string `json:"format"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type Job struct {
	ID              string     `json:"id"`
	State           State      `json:"state"`
	ErrorCode       string     `json:"error_code,omitempty"`
	Artifact        *Artifact  `json:"artifact,omitempty"`
	Created         time.Time  `json:"created"`
	Started         *time.Time `json:"started,omitempty"`
	Finished        *time.Time `json:"finished,omitempty"`
	DiagnosticCount int        `json:"diagnostic_count"`
}

type jobRecord struct {
	job                     Job
	request                 Request
	dir                     string
	inputBytes, outputBytes int64
	diag                    []document.Diagnostic
	cancel                  context.CancelFunc
	leases                  int
}

type Manager struct {
	limits Limits
	root   string
	ctx    context.Context
	stop   context.CancelFunc

	mu                        sync.Mutex
	ready                     *sync.Cond
	jobs                      map[string]*jobRecord
	queue                     []*jobRecord
	staging, running          int
	inputBytes, artifactBytes int64
	wg                        sync.WaitGroup
	readers                   map[*artifactReader]struct{}
	closed                    bool
	closeOnce                 sync.Once
	closeErr                  error
}

func defaultLimit[T comparable](value, fallback T) T {
	var zero T
	if value == zero {
		return fallback
	}
	return value
}

func NewManager(ctx context.Context, limits Limits) (*Manager, error) {
	limits.Workers = defaultLimit(limits.Workers, 2)
	limits.BudgetMiB = defaultLimit(limits.BudgetMiB, 512)
	limits.Queue = defaultLimit(limits.Queue, 8)
	limits.MaxJobs = defaultLimit(limits.MaxJobs, 32)
	limits.InputBytes = defaultLimit(limits.InputBytes, 128<<20)
	limits.ArtifactBytes = defaultLimit(limits.ArtifactBytes, 256<<20)
	limits.MaxArtifactBytes = defaultLimit(limits.MaxArtifactBytes, min(128<<20, limits.ArtifactBytes))
	limits.Retention = defaultLimit(limits.Retention, 15*time.Minute)
	limits.Timeout = defaultLimit(limits.Timeout, 2*time.Minute)
	if limits.Workers < 1 || limits.Workers > 8 || limits.BudgetMiB < jobMiB ||
		limits.BudgetMiB > 2048 || limits.Queue < 1 || limits.Queue > 128 ||
		limits.MaxJobs < 1 || limits.MaxJobs > 256 || limits.InputBytes < 1 ||
		limits.InputBytes > 1<<30 || limits.ArtifactBytes < 1 || limits.ArtifactBytes > 1<<30 ||
		limits.MaxArtifactBytes < 1 || limits.MaxArtifactBytes > limits.ArtifactBytes ||
		limits.Retention < time.Millisecond || limits.Retention > 24*time.Hour ||
		limits.Timeout < time.Millisecond || limits.Timeout > time.Hour {
		return nil, ErrLimit
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := os.MkdirTemp("", "fumiloom-jobs-")
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(ctx)
	m := &Manager{limits: limits, root: root, ctx: ctx, stop: stop, jobs: make(map[string]*jobRecord), readers: make(map[*artifactReader]struct{})}
	m.ready = sync.NewCond(&m.mu)
	for range min(limits.Workers, limits.BudgetMiB/jobMiB) {
		m.wg.Go(m.worker)
	}
	m.wg.Go(m.reap)
	context.AfterFunc(ctx, func() { _ = m.Close() })
	return m, nil
}

func (m *Manager) Submit(ctx context.Context, r Request) (Job, error) {
	if err := r.Validate(); err != nil {
		return Job{}, err
	}
	if r.Options.To == "" {
		return Job{}, ErrInvalid
	}
	total := jobInputSize(r)
	m.mu.Lock()
	if m.closed || m.ctx.Err() != nil {
		m.mu.Unlock()
		return Job{}, ErrClosed
	}
	if m.staging+len(m.queue) >= m.limits.Queue || m.staging+len(m.jobs) >= m.limits.MaxJobs {
		m.mu.Unlock()
		return Job{}, ErrBusy
	}
	if total > m.limits.InputBytes {
		m.mu.Unlock()
		return Job{}, ErrLimit
	}
	if total > m.limits.InputBytes-m.inputBytes {
		m.mu.Unlock()
		return Job{}, ErrBusy
	}
	m.staging++
	m.inputBytes += total
	m.wg.Add(1)
	m.mu.Unlock()

	defer m.wg.Done()
	ctx, cancel := context.WithTimeout(ctx, m.limits.Timeout)
	defer cancel()
	stop := context.AfterFunc(m.ctx, cancel)
	defer stop()
	dir, err := os.MkdirTemp(m.root, "job-")
	var staged Request
	if err == nil {
		staged, err = stageRequest(ctx, dir, r)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.staging--
	if err == nil {
		err = ctx.Err()
	}
	if m.closed || m.ctx.Err() != nil {
		err = ErrClosed
	}
	if err != nil {
		m.inputBytes -= total
		if dir != "" {
			_ = os.RemoveAll(dir)
		}
		return Job{}, err
	}
	id := rand.Text()
	for m.jobs[id] != nil {
		id = rand.Text()
	}
	j := &jobRecord{job: Job{ID: id, State: Queued, Created: time.Now().UTC()}, request: staged, dir: dir, inputBytes: total}
	m.jobs[id] = j
	m.queue = append(m.queue, j)
	m.ready.Signal()
	return j.job, nil
}

func jobInputSize(r Request) int64 {
	total := r.Input.Size
	for _, part := range r.Assets {
		total += part.Size
	}
	if r.GaijiMap != nil {
		total += r.GaijiMap.Size
	}
	return total
}

type stagedPart struct {
	path string
	file *os.File
	eof  bool
}

func (p *stagedPart) Read(b []byte) (int, error) {
	if p.eof {
		return 0, io.EOF
	}
	if p.file == nil {
		f, err := os.Open(p.path)
		if err != nil {
			return 0, err
		}
		p.file = f
	}
	n, err := p.file.Read(b)
	if err != nil {
		_ = p.file.Close()
		p.file = nil
		if err == io.EOF {
			p.eof = true
		}
	}
	return n, err
}

func (p *stagedPart) close() {
	if p.file != nil {
		_ = p.file.Close()
	}
}

func stageRequest(ctx context.Context, dir string, r Request) (Request, error) {
	stage := func(part Part) (Part, error) {
		f, err := os.CreateTemp(dir, "input-")
		if err != nil {
			return Part{}, err
		}
		n, err := io.Copy(f, part.open(ctx))
		if err = errors.Join(err, f.Close()); err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, ErrLimit) {
				return Part{}, ErrInvalid
			}
			return Part{}, err
		}
		if n != part.Size {
			return Part{}, ErrInvalid
		}
		return Part{Reader: &stagedPart{path: f.Name()}, Size: n}, nil
	}
	result := r
	var err error
	if result.Input, err = stage(r.Input); err != nil {
		return Request{}, err
	}
	result.Options.Authors = slices.Clone(r.Options.Authors)
	result.Assets = make(map[string]Part, len(r.Assets))
	for name, part := range r.Assets {
		if result.Assets[name], err = stage(part); err != nil {
			return Request{}, err
		}
	}
	if r.GaijiMap != nil {
		part, err := stage(*r.GaijiMap)
		if err != nil {
			return Request{}, err
		}
		result.GaijiMap = &part
	}
	return result, nil
}

func (m *Manager) worker() {
	for {
		m.mu.Lock()
		for !m.closed && (len(m.queue) == 0 || m.running >= m.workers()) {
			m.ready.Wait()
		}
		if m.closed {
			m.mu.Unlock()
			return
		}
		j := m.queue[0]
		m.queue = slices.Delete(m.queue, 0, 1)
		ctx, cancel := context.WithDeadline(m.ctx, j.job.Created.Add(m.limits.Timeout))
		j.cancel = cancel
		now := time.Now().UTC()
		j.job.Started = &now
		j.job.State = Running
		m.running++
		m.mu.Unlock()
		m.execute(ctx, j)
		cancel()
	}
}

func (m *Manager) workers() int {
	return min(m.limits.Workers, m.limits.BudgetMiB/jobMiB)
}

type cappedOutput struct {
	ctx       context.Context
	dst       io.Writer
	manager   *Manager
	job       *jobRecord
	remaining int64
}

func (w *cappedOutput) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	size := int64(len(p))
	if size > w.remaining {
		return 0, ErrLimit
	}
	if m := w.manager; m != nil {
		m.mu.Lock()
		if size > m.limits.ArtifactBytes-m.artifactBytes {
			m.mu.Unlock()
			return 0, ErrLimit
		}
		m.artifactBytes += size
		w.job.outputBytes += size
		m.mu.Unlock()
	}
	w.remaining -= size
	n, err := w.dst.Write(p)
	if err == nil && n != len(p) {
		return n, io.ErrShortWrite
	}
	return n, err
}

func (m *Manager) execute(ctx context.Context, j *jobRecord) {
	// Keep staged inputs separate from the completed artifact.
	r := j.request
	path := filepath.Join(j.dir, "artifact")
	hash := sha256.New()
	var result Result
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		writer := &cappedOutput{ctx: ctx, dst: io.MultiWriter(f, hash), manager: m, job: j, remaining: m.limits.MaxArtifactBytes}
		result, err = Convert(ctx, r, writer)
		err = errors.Join(err, f.Close())
	}
	var removedInput int64
	clean := func(p Part) {
		file := p.Reader.(*stagedPart)
		file.close()
		if err := os.Remove(file.path); err == nil || errors.Is(err, os.ErrNotExist) {
			removedInput += p.Size
		}
	}
	clean(r.Input)
	for _, part := range r.Assets {
		clean(part)
	}
	if r.GaijiMap != nil {
		clean(*r.GaijiMap)
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.running--
	m.ready.Broadcast()
	m.inputBytes -= removedInput
	j.inputBytes -= removedInput
	j.request = Request{}
	if canceled := ctx.Err(); canceled != nil {
		err = canceled
	}
	j.job.DiagnosticCount = len(result.Diagnostics)
	j.diag = slices.Clone(result.Diagnostics[:min(len(result.Diagnostics), maxStoredDiagnostics)])
	if err == nil && j.inputBytes != 0 {
		err = errors.New("could not release all staged inputs")
	}
	if err == nil {
		j.job.Artifact = &Artifact{ID: j.job.ID, Format: r.Options.To, Size: j.outputBytes, SHA256: hex.EncodeToString(hash.Sum(nil))}
		j.finish(Completed, "")
		return
	}
	if os.RemoveAll(j.dir) == nil {
		m.inputBytes -= j.inputBytes
		m.artifactBytes -= j.outputBytes
		j.inputBytes, j.outputBytes = 0, 0
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		j.finish(Canceled, contextio.ErrorCode(err))
	} else {
		j.finish(Failed, ErrorCode(err))
	}
}

// ErrorCode classifies conversion failures without exposing source text or host paths.
func ErrorCode(err error) string {
	if code := contextio.ErrorCode(err); code != "" {
		return code
	}
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrBusy):
		return "busy"
	case errors.Is(err, ErrClosed):
		return "closed"
	case errors.Is(err, ErrNotFound):
		return "not-found"
	case errors.Is(err, ErrConflict):
		return "state-conflict"
	case errors.Is(err, ErrLimit):
		return "resource-limit"
	case errors.Is(err, fumiloom.ErrStrictWarning):
		return "strict-warning"
	case errors.Is(err, ErrInvalid), errors.Is(err, fumiloom.ErrInvalidOptions):
		return "invalid-options"
	case errors.Is(err, document.ErrInvalid):
		return "invalid-document"
	default:
		return "conversion-failed"
	}
}

func (j *jobRecord) finish(state State, code string) {
	now := time.Now().UTC()
	j.job.State, j.job.ErrorCode, j.job.Finished = state, code, &now
}

func (m *Manager) withSlot(ctx context.Context, r Request, fn func(context.Context) (Result, error)) (Result, error) {
	if err := r.Validate(); err != nil {
		return Result{}, err
	}
	total := jobInputSize(r)
	m.mu.Lock()
	if m.closed || m.ctx.Err() != nil {
		m.mu.Unlock()
		return Result{}, ErrClosed
	}
	if total > m.limits.InputBytes {
		m.mu.Unlock()
		return Result{}, ErrLimit
	}
	if m.running >= m.workers() || len(m.queue) != 0 || total > m.limits.InputBytes-m.inputBytes {
		m.mu.Unlock()
		return Result{}, ErrBusy
	}
	m.running++
	m.inputBytes += total
	m.wg.Add(1)
	m.mu.Unlock()
	defer m.wg.Done()
	defer func() {
		m.mu.Lock()
		m.running--
		m.inputBytes -= total
		m.ready.Broadcast()
		m.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(ctx, m.limits.Timeout)
	defer cancel()
	stop := context.AfterFunc(m.ctx, cancel)
	defer stop()
	return fn(ctx)
}

func (m *Manager) Validate(ctx context.Context, r Request) (Result, error) {
	r.Options.To = ""
	return m.withSlot(ctx, r, func(ctx context.Context) (Result, error) { return Validate(ctx, r) })
}

func (m *Manager) Inspect(ctx context.Context, r Request, w io.Writer) (Result, error) {
	if w == nil {
		return Result{}, ErrInvalid
	}
	r.Options.To = "json"
	return m.withSlot(ctx, r, func(ctx context.Context) (Result, error) {
		return Inspect(ctx, r, &cappedOutput{ctx: ctx, dst: w, remaining: m.limits.MaxArtifactBytes})
	})
}

func (m *Manager) lookup(id string) (*jobRecord, error) {
	if m.closed || m.ctx.Err() != nil {
		return nil, ErrClosed
	}
	j := m.jobs[id]
	if j == nil || m.expired(j, time.Now()) {
		return nil, ErrNotFound
	}
	return j, nil
}

func (m *Manager) Status(id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, err := m.lookup(id)
	if err != nil {
		return Job{}, err
	}
	result := j.job
	if result.Artifact != nil {
		a := *result.Artifact
		result.Artifact = &a
	}
	if result.Started != nil {
		started := *result.Started
		result.Started = &started
	}
	if result.Finished != nil {
		finished := *result.Finished
		result.Finished = &finished
	}
	return result, nil
}

func (m *Manager) Cancel(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, err := m.lookup(id)
	if err != nil {
		return err
	}
	switch j.job.State {
	case Queued:
		m.queue = slices.DeleteFunc(m.queue, func(record *jobRecord) bool { return record == j })
		j.request = Request{}
		if err := os.RemoveAll(j.dir); err == nil {
			m.inputBytes -= j.inputBytes
			j.inputBytes = 0
		}
		j.finish(Canceled, "conversion-canceled")
	case Running:
		j.cancel()
	case Canceled:
		return nil
	default:
		return ErrConflict
	}
	return nil
}

func (m *Manager) Diagnostics(id string, offset, limit int) ([]document.Diagnostic, int, error) {
	if offset < 0 || limit < 1 || limit > MaxDiagnosticPage {
		return nil, 0, ErrInvalid
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	j, err := m.lookup(id)
	if err != nil {
		return nil, 0, err
	}
	offset = min(offset, len(j.diag))
	return slices.Clone(j.diag[offset:min(offset+limit, len(j.diag))]), j.job.DiagnosticCount, nil
}

type artifactReader struct {
	file    *os.File
	manager *Manager
	job     *jobRecord
	once    sync.Once
	err     error
}

func (r *artifactReader) Read(p []byte) (int, error) { return r.file.Read(p) }

func (r *artifactReader) Close() error {
	r.once.Do(func() {
		r.err = r.file.Close()
		r.manager.mu.Lock()
		defer r.manager.mu.Unlock()
		delete(r.manager.readers, r)
		r.job.leases--
	})
	return r.err
}

func (m *Manager) Artifact(id string) (Artifact, io.ReadCloser, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, err := m.lookup(id)
	if err != nil {
		return Artifact{}, nil, err
	}
	if j.job.State != Completed {
		return Artifact{}, nil, ErrNotFound
	}
	if len(m.readers) >= 64 {
		return Artifact{}, nil, ErrBusy
	}
	f, err := os.Open(filepath.Join(j.dir, "artifact"))
	if err != nil {
		return Artifact{}, nil, err
	}
	j.leases++
	reader := &artifactReader{file: f, manager: m, job: j}
	m.readers[reader] = struct{}{}
	return *j.job.Artifact, reader, nil
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	j, err := m.lookup(id)
	if err != nil {
		return err
	}
	if j.job.Finished == nil || j.leases != 0 {
		return ErrConflict
	}
	return m.remove(j)
}

func (m *Manager) remove(j *jobRecord) error {
	if err := os.RemoveAll(j.dir); err != nil {
		return err
	}
	m.inputBytes -= j.inputBytes
	m.artifactBytes -= j.outputBytes
	delete(m.jobs, j.job.ID)
	return nil
}

func (m *Manager) expired(j *jobRecord, now time.Time) bool {
	return j.job.Finished != nil && !now.Before(j.job.Finished.Add(m.limits.Retention))
}

func (m *Manager) reap() {
	tick := time.NewTicker(min(m.limits.Retention, time.Second))
	defer tick.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case now := <-tick.C:
			m.mu.Lock()
			for _, j := range m.jobs {
				if j.leases == 0 && m.expired(j, now) {
					_ = m.remove(j)
				}
			}
			m.mu.Unlock()
		}
	}
}

func (m *Manager) Close() error {
	m.closeOnce.Do(func() {
		m.mu.Lock()
		m.closed = true
		m.stop()
		m.ready.Broadcast()
		readers := make([]*artifactReader, 0, len(m.readers))
		for reader := range m.readers {
			readers = append(readers, reader)
		}
		m.mu.Unlock()
		for _, reader := range readers {
			_ = reader.Close()
		}
		m.wg.Wait()
		m.closeErr = os.RemoveAll(m.root)
		m.mu.Lock()
		clear(m.jobs)
		m.queue = nil
		m.mu.Unlock()
	})
	return m.closeErr
}
