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
	"syscall"
	"time"

	"github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/application"
	"github.com/geekjapan/FumiLoom/document"
	"github.com/geekjapan/FumiLoom/gaiji"
	"github.com/geekjapan/FumiLoom/internal/contextio"
	"github.com/geekjapan/FumiLoom/internal/fileio"
	"github.com/geekjapan/FumiLoom/resource"
)

var releaseVersion, sourceCommit string

const usage = `Usage:
  fumiloom convert INPUT --from FORMAT --to FORMAT -o OUTPUT [--force]
  fumiloom inspect INPUT --from FORMAT [--format json]
  fumiloom validate INPUT --from FORMAT
  fumiloom batch --output-dir DIRECTORY --to FORMAT [--jobs N] [--input-dir DIR | FILE...]
  fumiloom serve --token-file FILE [--listen 127.0.0.1:0]
  fumiloom studio --token-file FILE [--listen 127.0.0.1:0]
  fumiloom mcp --input-root DIR --output-root DIR
  fumiloom formats
  fumiloom version
  fumiloom help
Common options: --strict, --timeout DURATION, --encoding {utf-8|shift_jis|cp932}, --diagnostics-format {text|json}
                --writing-mode {horizontal|vertical}, --resource-root DIRECTORY
                --gaiji-policy {resolve|preserve}, --gaiji-map FILE
Aozora options: --web-novel
ZIP options: --entry PATH --entry-format FORMAT --encoding ENCODING (all required)
Metadata options: --title TITLE, --author AUTHOR (repeatable), --language LANG, --identifier ID,
                  --modified YYYY-MM-DDTHH:MM:SSZ
`

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		// A closed peer output must reach manager cleanup as a write error.
		signal.Ignore(syscall.SIGPIPE)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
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
	case "serve", "studio", "mcp":
		return runService(ctx, command, args, stdout, stderr)
	case "formats", "version", "help", "--help", "-h":
		if len(args) != 0 {
			fmt.Fprint(stderr, usage)
			return 2
		}
		var err error
		if command == "formats" {
			err = json.NewEncoder(stdout).Encode(application.Formats())
		} else if command == "version" {
			_, err = fmt.Fprintln(stdout, "fumiloom", version())
		} else {
			_, err = fmt.Fprint(stdout, usage)
		}
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "convert", "inspect", "validate", "batch":
	default:
		fmt.Fprint(stderr, usage)
		return 2
	}

	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { fmt.Fprint(stderr, usage) }
	var opts fumiloom.Options
	flags.BoolVar(&opts.WebNovel, "web-novel", false, "enable Web novel annotations for aozora")
	flags.StringVar(&opts.From, "from", "", "input format")
	timeout := flags.Duration("timeout", 0, "maximum conversion time (0 disables)")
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
	var batch fumiloom.BatchOptions
	switch command {
	case "convert":
		flags.StringVar(&opts.To, "to", "", "output format")
		flags.StringVar(&output, "o", "", "output file")
		flags.StringVar(&output, "output", "", "output file")
		flags.BoolVar(&force, "force", false, "replace existing output")
	case "batch":
		flags.StringVar(&opts.To, "to", "", "output format")
		flags.StringVar(&batch.OutputDir, "output-dir", "", "existing destination directory")
		flags.StringVar(&batch.InputDir, "input-dir", "", "scan supported files in this directory")
		flags.IntVar(&batch.Workers, "jobs", 1, "maximum workers (1–8)")
		flags.IntVar(&batch.BudgetMiB, "budget-mib", 512, "aggregate admission budget in MiB")
		flags.BoolVar(&batch.FailFast, "fail-fast", false, "cancel on first job failure")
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
	if *timeout < 0 {
		fmt.Fprintln(stderr, "--timeout must be non-negative")
		return 2
	}
	if *timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *timeout)
		defer cancel()
	}
	if command == "batch" {
		if *diagnosticsFormat != "json" && *diagnosticsFormat != "text" {
			fmt.Fprintln(stderr, "invalid diagnostics format")
			return 2
		}
		return runBatch(ctx, stdout, stderr, inputs, opts, batch, resourceRoot, mapFile)
	}
	if err := opts.Validate(); err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if (opts.From == "zip" || opts.From == "cbz") && resourceRoot != "" {
		fmt.Fprintln(stderr, "--resource-root cannot be used with archives")
		return 2
	}
	if len(inputs) != 1 || inputs[0] == "" ||
		(*diagnosticsFormat != "text" && *diagnosticsFormat != "json") ||
		(command == "inspect" && opts.To != "json") ||
		(command == "convert" && (output == "" || opts.To == "")) {
		fmt.Fprint(stderr, usage)
		return 2
	}

	operationError := func(err error) int {
		if code := contextio.ErrorCode(err); *diagnosticsFormat == "json" && code != "" {
			json.NewEncoder(stderr).Encode(map[string]string{"code": code, "severity": "error", "message": err.Error()})
		} else {
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	input, err := openInput(ctx, inputs[0])
	if err != nil {
		return operationError(err)
	}
	defer input.Close()
	var images imageInputs
	if mapFile != "" {
		file, err := openInput(ctx, mapFile)
		if err != nil {
			return operationError(err)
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
			if code := mapExitCode(err); code == 2 {
				fmt.Fprintln(stderr, err)
				return code
			}
			return operationError(err)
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
		diagnostics, err := application.ConvertStream(ctx, input, w, opts)
		// The final context error is reported after temporary output cleanup.
		if code := contextio.ErrorCode(err); code != "" && len(diagnostics) > 0 && diagnostics[len(diagnostics)-1].Code == code {
			diagnostics = diagnostics[:len(diagnostics)-1]
		}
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
		return operationError(err)
	}
	return 0
}

func productVersion() string {
	version := releaseVersion
	if version == "" {
		version = "(devel)"
		if build, ok := debug.ReadBuildInfo(); ok && build.Main.Version != "" {
			version = build.Main.Version
		}
	}
	return version
}

func version() string {
	if sourceCommit == "" {
		return productVersion()
	}
	return productVersion() + " " + sourceCommit
}

func mapExitCode(err error) int {
	if errors.Is(err, gaiji.ErrInvalidMap) {
		return 2
	}
	return 1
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
	return fileio.OpenRegular(ctx, nil, path)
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
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	name := filepath.Base(path)
	if err := checkDestination(dir, in, images.opened, name, force); err != nil {
		return err
	}
	var replace func() error
	if force {
		replace = func() error { return checkDestination(dir, in, images.opened, name, true) }
	}
	return fileio.Write(ctx, dir, name, write, replace)
}

func checkDestination(dir *os.Root, in os.FileInfo, images []os.FileInfo, path string, force bool) error {
	out, err := dir.Lstat(path)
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
