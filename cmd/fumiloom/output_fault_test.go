package main

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Inject failures after the first successful write, including a failed final close.
func TestOutputFaultKeepsPreviousFile(t *testing.T) {
	for _, stage := range []string{"write", "close"} {
		t.Run(stage, func(t *testing.T) {
			dir := t.TempDir()
			source, err := os.Create(filepath.Join(dir, "source"))
			if err != nil {
				t.Fatal(err)
			}
			defer source.Close()
			destination := filepath.Join(dir, "book")
			if err := os.WriteFile(destination, []byte("previous"), 0600); err != nil {
				t.Fatal(err)
			}
			err = writeOutput(t.Context(), source, &imageInputs{}, destination, true, func(w io.Writer) error {
				if _, err := io.WriteString(w, "incomplete"); err != nil {
					return err
				}
				if stage == "close" {
					return w.(*os.File).Close()
				}
				return io.ErrUnexpectedEOF
			})
			if stage == "write" && !errors.Is(err, io.ErrUnexpectedEOF) || stage == "close" && !errors.Is(err, os.ErrClosed) {
				t.Fatalf("unexpected %s failure: %v", stage, err)
			}
			got, err := os.ReadFile(destination)
			if err != nil || string(got) != "previous" {
				t.Fatalf("previous output lost: %q %v", got, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 2 {
				t.Fatalf("temporary output leaked: %v %v", entries, err)
			}
		})
	}
}

func TestInterruptedProcessKeepsPreviousFile(t *testing.T) {
	const marker = "FUMILOOM_TEST_EXIT_BEFORE_COMMIT"
	if os.Getenv(marker) == "1" {
		source, err := os.Open("source")
		if err != nil {
			t.Fatal(err)
		}
		defer source.Close()
		err = writeOutput(t.Context(), source, &imageInputs{}, "book", true, func(w io.Writer) error {
			if _, err := io.WriteString(w, "partial"); err != nil {
				return err
			}
			os.Exit(37)
			return nil
		})
		t.Fatalf("fault injection did not exit: %v", err)
	}
	dir := t.TempDir()
	for _, name := range []string{"source", "book"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("previous"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, "-test.run=^TestInterruptedProcessKeepsPreviousFile$")
	cmd.Dir, cmd.Env = dir, append(os.Environ(), marker+"=1")
	var exit *exec.ExitError
	if err := cmd.Run(); !errors.As(err, &exit) || exit.ExitCode() != 37 {
		t.Fatalf("expected controlled termination, got %v", err)
	}
	for _, name := range []string{"source", "book"} {
		got, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || string(got) != "previous" {
			t.Fatalf("%s changed after process termination: %q %v", name, got, err)
		}
	}
}
