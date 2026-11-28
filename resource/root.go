// Package resource resolves offline manuscript images and validates their publication bytes.
package resource

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"syscall"

	"github.com/geekjapan/FumiLoom/document"
)

// Resolver opens a validated relative reference. Implementations must respect ctx,
// confine access to authorized content, and return a stream the caller may close.
type Resolver interface {
	Open(ctx context.Context, path string) (io.ReadCloser, error)
}

type Root struct{ dir *os.Root }

func OpenRoot(path string) (*Root, error) {
	if !localRootSupported {
		return nil, ErrRoot
	}
	dir, err := os.OpenRoot(path)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrRoot, err)
	}
	return &Root{dir}, nil
}

func (r *Root) Close() error { return r.dir.Close() }

func (r *Root) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	f, err := r.OpenFile(ctx, path)
	if err != nil {
		return nil, err
	}
	return f, nil
}

// OpenFile returns the checked handle so output owners can compare file identities.
func (r *Root) OpenFile(ctx context.Context, path string) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := document.ValidateResourcePath(path); err != nil {
		return nil, ErrPath
	}
	if mediaType(path) == "" {
		return nil, ErrContent
	}
	if r == nil || r.dir == nil {
		return nil, ErrRoot
	}
	f, err := r.dir.OpenFile(path, os.O_RDONLY|localReadFlags, 0)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%w: %w", ErrMissing, err)
		}
		// Root reports a confinement denial without an exported error sentinel.
		var errno syscall.Errno
		if !errors.As(err, &errno) && !errors.Is(err, fs.ErrClosed) {
			return nil, fmt.Errorf("%w: %w", ErrPath, err)
		}
		return nil, fmt.Errorf("%w: %w", ErrIO, err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%w: %w", ErrIO, err)
	}
	if !st.Mode().IsRegular() {
		f.Close()
		return nil, ErrPath
	}
	if st.Size() > document.MaxResourceBytes {
		f.Close()
		return nil, ErrLimit
	}
	return f, nil
}
