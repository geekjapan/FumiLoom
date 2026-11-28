package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/format"
	"github.com/geekjapan/FumiLoom/gaiji"
	"github.com/geekjapan/FumiLoom/resource"
)

const usage = `Usage:
  fumiloom convert INPUT --from FORMAT --to FORMAT -o OUTPUT [--force]
  fumiloom inspect INPUT --from FORMAT [--format json]
  fumiloom validate INPUT --from FORMAT
  fumiloom formats
  fumiloom version
  fumiloom help
Common options: --strict, --encoding {utf-8|shift_jis|cp932}, --diagnostics-format {text|json}
                --writing-mode {horizontal|vertical}, --resource-root DIRECTORY
                --gaiji-policy {resolve|preserve}, --gaiji-map FILE
ZIP options: --entry PATH --entry-format FORMAT --encoding ENCODING (all required)
Metadata options: --title TITLE, --author AUTHOR (repeatable), --language LANG, --identifier ID,
                  --modified YYYY-MM-DDTHH:MM:SSZ
`

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	command := args[0]
	args = args[1:]
	switch command {
	case "formats", "version", "help", "--help", "-h":
		if len(args) != 0 {
			fmt.Fprint(stderr, usage)
			return 2
		}
		var err error
		if command == "formats" {
			err = json.NewEncoder(stdout).Encode(map[string][]format.Profile{"readers": format.Readers(), "writers": format.Writers()})
		} else if command == "version" {
			version := "(devel)"
			if build, ok := debug.ReadBuildInfo(); ok && build.Main.Version != "" {
				version = build.Main.Version
			}
			_, err = fmt.Fprintln(stdout, "fumiloom", version)
		} else {
			_, err = fmt.Fprint(stdout, usage)
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "convert", "inspect", "validate":
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}

	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage) }
	var opts fumiloom.Options
	flags.StringVar(&opts.From, "from", "", "input format")
	flags.BoolVar(&opts.Strict, "strict", false, "fail on warnings")

	stringOption := func(name, description string, target *string) {
		flags.Func(name, description, func(value string) error {
			if strings.TrimSpace(value) == "" {
				return errors.New("expected a non-empty value")
			}
			*target = value
			return nil
		})
	}
	stringOption("encoding", "input encoding", &opts.Encoding)
	stringOption("entry", "path to ZIP manuscript", &opts.Entry)
	stringOption("entry-format", "ZIP manuscript format", &opts.EntryFormat)
	var resourceRoot, mapFile string
	stringOption("gaiji-policy", "external character policy", &opts.GaijiPolicy)
	stringOption("gaiji-map", "authorized local external character map", &mapFile)
	stringOption("writing-mode", "default writing direction", &opts.WritingMode)
	stringOption("resource-root", "directory for manuscript images", &resourceRoot)
	stringOption("title", "publication title", &opts.Title)
	stringOption("language", "publication language", &opts.Language)
	stringOption("identifier", "publication identifier", &opts.Identifier)
	flags.Func("author", "publication author (repeatable)", func(value string) error {
		opts.Authors = append(opts.Authors, value)
		return nil
	})
	diagnosticsFormat := flags.String("diagnostics-format", "text", "diagnostics format")
	flags.Func("modified", "publication modification time in UTC", func(value string) error {
		const layout = "2006-01-02T15:04:05Z"
		stamp, err := time.Parse(layout, value)
		if err != nil || stamp.Year() == 0 || stamp.Format(layout) != value {
			return errors.New("expected YYYY-MM-DDTHH:MM:SSZ with year 0001–9999")
		}
		opts.Modified = value
		return nil
	})
	var output string
	var force bool
	switch command {
	case "convert":
		flags.StringVar(&opts.To, "to", "", "output format")
		flags.StringVar(&output, "o", "", "output file")
		flags.StringVar(&output, "output", "", "output file")
		flags.BoolVar(&force, "force", false, "replace existing output")
	case "inspect":
		flags.StringVar(&opts.To, "format", "json", "inspection format")
	}

	var inputs []string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		inputs, args = []string{args[0]}, args[1:]
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	inputs = append(inputs, flags.Args()...)
	if err := opts.ValidateFormats(); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if (opts.From == "zip" || opts.From == "cbz") && resourceRoot != "" {
		fmt.Fprintln(stderr, "--resource-root cannot be used with archives")
		return 2
	}
	if !gaiji.ValidPolicy(opts.GaijiPolicy) || len(inputs) != 1 || inputs[0] == "" ||
		(*diagnosticsFormat != "text" && *diagnosticsFormat != "json") ||
		(command == "inspect" && opts.To != "json") ||
		(command == "convert" && (output == "" || opts.To == "")) {
		fmt.Fprint(stderr, usage)
		return 2
	}

	input, err := openInput(ctx, inputs[0])
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer input.Close()
	var images imageInputs
	if mapFile != "" {
		file, err := openInput(ctx, mapFile)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		defer file.Close()
		info, err := file.Stat()
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		images.opened = append(images.opened, info)
		opts.GaijiMap, err = gaiji.Load(ctx, file)
		if err != nil {
			fmt.Fprintln(stderr, err)
			if errors.Is(err, gaiji.ErrInvalidMap) {
				return 2
			}
			return 1
		}
	}
	if resourceRoot != "" {
		root, err := resource.OpenRoot(resourceRoot)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		defer root.Close()
		opts.Resolver = root
		if force {
			images.root = root
			opts.Resolver = &images
		}
	}
	stopRead := context.AfterFunc(ctx, func() { input.Close() })
	defer stopRead()
	convert := func(w io.Writer) error {
		diagnostics, err := fumiloom.Convert(ctx, input, w, opts)
		return reportDiagnostics(stderr, *diagnosticsFormat, diagnostics, err)
	}

	if command == "convert" {
		err = writeOutput(ctx, input, &images, output, force, convert)
	} else {
		err = convert(stdout)
	}
	if errors.Is(err, fumiloom.ErrInvalidOptions) {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if errors.Is(err, document.ErrInvalid) {
		return 3
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func reportDiagnostics(stderr io.Writer, format string, diagnostics []document.Diagnostic, err error) error {
	reportedError := false
	for _, d := range diagnostics {
		if d.Severity == "error" {
			reportedError = true
		}
		var writeErr error
		if format == "json" {
			writeErr = json.NewEncoder(stderr).Encode(d)
		} else {
			source := ""
			if d.Source != "" {
				source = fmt.Sprintf(" %q", d.Source)
			}
			_, writeErr = fmt.Fprintf(stderr, "%s %s%s [%d,%d) %q\n", d.Severity, d.Code, source, d.Span.Start, d.Span.End, d.Message)
		}
		if writeErr != nil {
			return writeErr
		}
	}
	if !errors.Is(err, fumiloom.ErrInvalidOptions) && errors.Is(err, document.ErrInvalid) && !reportedError && !errors.Is(err, fumiloom.ErrStrictWarning) {
		if format == "json" {
			if writeErr := json.NewEncoder(stderr).Encode(map[string]string{"code": "invalid-document", "severity": "error", "message": err.Error()}); writeErr != nil {
				return writeErr
			}
		} else if _, writeErr := fmt.Fprintln(stderr, err); writeErr != nil {
			return writeErr
		}
	}
	return err
}

func openInput(ctx context.Context, path string) (*os.File, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("input %q must be a regular file", path)
	}
	input, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	opened, err := input.Stat()
	if err == nil && (!opened.Mode().IsRegular() || !os.SameFile(info, opened)) {
		err = fmt.Errorf("input %q changed during open", path)
	}
	if err != nil {
		input.Close()
		return nil, err
	}
	return input, nil
}

type imageInputs struct {
	root   *resource.Root
	opened []os.FileInfo
}

func (images *imageInputs) Open(ctx context.Context, path string) (io.ReadCloser, error) {
	f, err := images.root.OpenFile(ctx, path)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		f.Close()
		return nil, err
	}
	images.opened = append(images.opened, info)
	return f, nil
}

func writeOutput(ctx context.Context, input *os.File, images *imageInputs, path string, force bool, write func(io.Writer) error) error {
	in, err := input.Stat()
	if err != nil {
		return err
	}
	if err := checkDestination(in, images.opened, path, force); err != nil {
		return err
	}

	temp, err := os.CreateTemp(filepath.Dir(path), ".fumiloom-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	err = write(temp)
	closeErr := temp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if force {
		if err := checkDestination(in, images.opened, path, true); err != nil {
			return err
		}
		return os.Rename(temp.Name(), path)
	}
	// A link creates the destination only if its name is still unused.
	return os.Link(temp.Name(), path)
}

func checkDestination(in os.FileInfo, images []os.FileInfo, path string, force bool) error {
	out, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if os.SameFile(in, out) {
		return fmt.Errorf("output %q refers to the input file", path)
	}
	if !force || !out.Mode().IsRegular() {
		return fmt.Errorf("output %q already exists (use --force to replace a regular file)", path)
	}
	for _, image := range images {
		if os.SameFile(image, out) {
			return fmt.Errorf("output %q refers to an input image or gaiji map", path)
		}
	}
	return nil
}
