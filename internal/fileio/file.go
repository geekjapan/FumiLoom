// Package fileio opens regular inputs and publishes completed files.
package fileio

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
)

// OpenRegular opens an explicitly named input, or a direct directory entry in
// the supplied root. Directory discovery never grants authority to follow links.
func OpenRegular(ctx context.Context, root *os.Root, path string) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	stat := os.Stat
	if root != nil {
		stat = root.Lstat
	}
	before, err := stat(path)
	if err != nil {
		return nil, err
	}
	return OpenSnapshot(ctx, root, path, before)
}

// OpenSnapshot enforces the identity selected during batch planning.
func OpenSnapshot(ctx context.Context, root *os.Root, path string, before os.FileInfo) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	open := os.OpenFile
	if root != nil {
		open = root.OpenFile
	}
	if !before.Mode().IsRegular() {
		return nil, fmt.Errorf("input %q must be a regular file", path)
	}
	f, err := open(path, os.O_RDONLY|readFlags, 0)
	if err != nil {
		return nil, err
	}
	after, err := f.Stat()
	if err == nil && (!after.Mode().IsRegular() || !os.SameFile(before, after)) {
		err = fmt.Errorf("input %q changed during open", path)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// Write stages in the authorized destination directory. A nil replace check
// publishes with create-only semantics even when another process wins the race.
func Write(ctx context.Context, dir *os.Root, name string, write func(io.Writer) error, replace func() error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	tmp := ".fumiloom-" + rand.Text()
	f, err := dir.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer dir.Remove(tmp)
	defer f.Close()
	err = write(f)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if replace != nil {
		if err := replace(); err != nil {
			return err
		}
		return dir.Rename(tmp, name)
	}
	return dir.Link(tmp, name)
}
