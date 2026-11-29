// The embedding example converts a caller-owned stream with typed settings.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/geekjapan/FumiLoom/application"
)

func openPart(path string) (*os.File, application.Part, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, application.Part{}, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, application.Part{}, err
	}
	return file, application.Part{Reader: file, Size: info.Size()}, nil
}

func run() error {
	if len(os.Args) != 3 && len(os.Args) != 4 {
		return fmt.Errorf("usage: embed OPTIONS_JSON MANUSCRIPT [RESOURCES_JSON]")
	}
	var settings application.Settings
	if err := json.Unmarshal([]byte(os.Args[1]), &settings); err != nil {
		return err
	}
	source, input, err := openPart(os.Args[2])
	if err != nil {
		return err
	}
	defer source.Close()
	req := application.Request{Options: settings, Input: input}
	if len(os.Args) == 4 {
		var files struct {
			Assets map[string]string `json:"assets"`
			Gaiji  string            `json:"gaiji_map"`
		}
		if err := json.Unmarshal([]byte(os.Args[3]), &files); err != nil {
			return err
		}
		for name, path := range files.Assets {
			asset, part, err := openPart(path)
			if err != nil {
				return err
			}
			defer asset.Close()
			if req.Assets == nil {
				req.Assets = make(map[string]application.Part)
			}
			req.Assets[name] = part
		}
		if files.Gaiji != "" {
			gaiji, part, err := openPart(files.Gaiji)
			if err != nil {
				return err
			}
			defer gaiji.Close()
			req.GaijiMap = &part
		}
	}
	result, err := application.Convert(context.Background(), req, os.Stdout)
	diagnostics := json.NewEncoder(os.Stderr)
	for _, item := range result.Diagnostics {
		if reportErr := diagnostics.Encode(item); reportErr != nil {
			return reportErr
		}
	}
	return err
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
