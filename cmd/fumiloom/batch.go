package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"github.com/geekjapan/FumiLoom"
	"github.com/geekjapan/FumiLoom/application"
	"github.com/geekjapan/FumiLoom/gaiji"
	"github.com/geekjapan/FumiLoom/resource"
)

func runBatch(ctx context.Context, stdout, stderr io.Writer, inputs []string, options fumiloom.Options, cfg fumiloom.BatchOptions, resourceDir, mapFile string) int {
	if len(inputs) > fumiloom.MaxBatchJobs || cfg.Workers < 1 || cfg.BudgetMiB < 1 || !gaiji.ValidPolicy(options.GaijiPolicy) {
		fmt.Fprintln(stderr, "invalid batch options")
		return 2
	}
	if mapFile != "" {
		f, err := openInput(ctx, mapFile)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		defer f.Close()
		options.GaijiMap, err = gaiji.Load(ctx, f)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return mapExitCode(err)
		}
	}
	if resourceDir != "" {
		r, err := resource.OpenRoot(resourceDir)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		defer r.Close()
		options.Resolver = r
	}
	cfg.DirectoryOptions = options
	jobs := make([]fumiloom.BatchJob, len(inputs))
	for i, input := range inputs {
		jobs[i] = fumiloom.BatchJob{Input: input, Options: options}
	}
	results, err := application.BatchFiles(ctx, jobs, cfg)
	if results != nil {
		if writeErr := json.NewEncoder(stdout).Encode(results); writeErr != nil {
			fmt.Fprintln(stderr, writeErr)
			return 1
		}
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		if errors.Is(err, fumiloom.ErrInvalidOptions) {
			return 2
		}
		return 1
	}
	return 0
}
