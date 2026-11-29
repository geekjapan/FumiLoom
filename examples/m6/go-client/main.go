// The independent REST example submits a multipart upload and verifies its output.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type artifact struct {
	ID     string `json:"id"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type job struct {
	ID       string    `json:"id"`
	State    string    `json:"state"`
	Artifact *artifact `json:"artifact"`
}

type client struct {
	api   *http.Client
	base  string
	token string
}

func (c client) request(ctx context.Context, method, path, contentType string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.api.Do(req)
	if err != nil {
		return nil, err
	}
	if res.StatusCode < 200 || res.StatusCode >= 300 {
		res.Body.Close()
		return nil, fmt.Errorf("request returned HTTP %d", res.StatusCode)
	}
	return res, nil
}

func (c client) getJob(ctx context.Context, method, path, contentType string, body io.Reader) (job, error) {
	var result job
	res, err := c.request(ctx, method, path, contentType, body)
	if err != nil {
		return result, err
	}
	defer res.Body.Close()
	err = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&result)
	return result, err
}

func run() error {
	if len(os.Args) != 5 {
		return fmt.Errorf("usage: go-client URL TOKEN_FILE MANUSCRIPT OUTPUT")
	}
	base, err := url.Parse(os.Args[1])
	if err != nil || base.Scheme != "http" || (base.Hostname() != "127.0.0.1" && base.Hostname() != "::1") ||
		base.User != nil || base.Port() == "" || strings.Trim(base.Path, "/") != "" || base.RawQuery != "" || base.Fragment != "" {
		return fmt.Errorf("expected a loopback HTTP origin")
	}
	token, err := os.ReadFile(os.Args[2])
	if err != nil {
		return err
	}
	c := client{
		api: &http.Client{
			Transport:     &http.Transport{},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Timeout:       30 * time.Second,
		},
		base: "http://" + base.Host, token: strings.TrimSpace(string(token)),
	}
	defer c.api.CloseIdleConnections()
	file, err := os.Open(os.Args[3])
	if err != nil {
		return err
	}
	defer file.Close()
	body := new(bytes.Buffer)
	form := multipart.NewWriter(body)
	if err := form.WriteField("options", `{"from":"markdown","to":"epub"}`); err != nil {
		return err
	}
	part, err := form.CreateFormFile("manuscript", "manuscript")
	if err != nil {
		return err
	}
	count, err := io.Copy(part, io.LimitReader(file, (8<<20)+1))
	if err != nil || count > 8<<20 {
		return fmt.Errorf("failed to read manuscript within 8 MiB")
	}
	if err := form.Close(); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 130*time.Second)
	defer cancel()
	result, err := c.getJob(ctx, http.MethodPost, "/v1/jobs", form.FormDataContentType(), body)
	if err != nil {
		return err
	}
	path := "/v1/jobs/" + result.ID
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if response, err := c.request(cleanup, http.MethodDelete, path, "", nil); err == nil {
			response.Body.Close()
		}
	}()
	for result.State == "queued" || result.State == "running" {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(30 * time.Millisecond):
		}
		result, err = c.getJob(ctx, http.MethodGet, path, "", nil)
		if err != nil {
			return err
		}
	}
	if result.State != "completed" || result.Artifact == nil {
		return fmt.Errorf("conversion ended in %s", result.State)
	}
	item := result.Artifact
	res, err := c.request(ctx, http.MethodGet, "/v1/artifacts/"+item.ID, "", nil)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	disposition, _, err := mime.ParseMediaType(res.Header.Get("Content-Disposition"))
	if err != nil || disposition != "attachment" || item.Size < 0 || item.Size > 128<<20 {
		return fmt.Errorf("invalid artifact metadata")
	}
	payload, err := io.ReadAll(io.LimitReader(res.Body, item.Size+1))
	if err != nil {
		return err
	}
	sum := sha256.Sum256(payload)
	if int64(len(payload)) != item.Size || hex.EncodeToString(sum[:]) != item.SHA256 {
		return fmt.Errorf("artifact does not match the reported size and SHA-256")
	}
	output, err := os.OpenFile(os.Args[4], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err := output.Write(payload); err != nil {
		output.Close()
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	fmt.Println(item.SHA256)
	return nil
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
