package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/geekjapan/FumiLoom/application"
	"github.com/geekjapan/FumiLoom/internal/localweb"
	"github.com/geekjapan/FumiLoom/internal/mcpstdio"
	"github.com/geekjapan/FumiLoom/internal/studio"
)

const mcpShutdownGrace = 5 * time.Second

var errMCPShutdown = errors.New("MCP shutdown timed out; check the output directory for temporary files")

func runService(ctx context.Context, command string, args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	var inputRoot, outputRoot, listen, tokenFile string
	if command == "mcp" {
		flags.StringVar(&inputRoot, "input-root", "", "authorized directory for imported files")
		flags.StringVar(&outputRoot, "output-root", "", "separate authorized directory for artifact export")
	} else {
		flags.StringVar(&listen, "listen", "127.0.0.1:0", "numeric loopback address and port")
		flags.StringVar(&tokenFile, "token-file", "", "new file in a private directory for the bearer token")
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() != 0 || (command == "mcp" && (inputRoot == "" || outputRoot == "")) ||
		(command != "mcp" && tokenFile == "") {
		flags.Usage()
		return 2
	}

	manager, err := application.NewManager(ctx, application.Limits{})
	if err != nil {
		fmt.Fprintln(stderr, "could not start job manager")
		return 1
	}
	defer manager.Close()
	if command == "mcp" {
		result := make(chan error, 1)
		go func() {
			result <- mcpstdio.Run(ctx, os.Stdin, stdout, manager, inputRoot, outputRoot, productVersion())
		}()
		err = waitMCP(ctx, result)
	} else {
		var ui http.Handler
		if command == "studio" {
			ui = studio.Handler()
		}
		err = serveLocal(ctx, manager, ui, listen, tokenFile, stdout)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		if command == "mcp" && !errors.Is(err, errMCPShutdown) {
			fmt.Fprintln(stderr, "MCP stopped: check the disjoint input and output directories and the stdio connection")
		} else {
			fmt.Fprintln(stderr, err)
		}
		return 1
	}
	return 0
}

func waitMCP(ctx context.Context, result <-chan error) error {
	select {
	case err := <-result:
		return err
	case <-ctx.Done():
	}
	// Give canceled tool calls time to remove their staged exports.
	timer := time.NewTimer(mcpShutdownGrace)
	defer timer.Stop()
	select {
	case err := <-result:
		return err
	case <-timer.C:
		return errMCPShutdown
	}
}

func serveLocal(ctx context.Context, manager *application.Manager, ui http.Handler, listen, tokenFile string, stdout io.Writer) error {
	token := localweb.NewToken()
	f, err := os.OpenFile(tokenFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("cannot create token file; use a new path in a private directory")
	}
	identity, statErr := f.Stat()
	defer func() {
		if current, err := os.Lstat(tokenFile); err == nil && identity != nil && os.SameFile(identity, current) {
			os.Remove(tokenFile)
		}
	}()
	_, writeErr := fmt.Fprintln(f, token)
	if err := errors.Join(statErr, writeErr, f.Close()); err != nil {
		return errors.New("cannot write token file")
	}
	return localweb.Run(ctx, listen, token, productVersion(), manager, ui, func(addr string) {
		fmt.Fprintln(stdout, "http://"+addr)
	})
}
