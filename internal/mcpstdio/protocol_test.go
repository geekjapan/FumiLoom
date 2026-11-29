package mcpstdio

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/geekjapan/FumiLoom/application"
)

func TestStdioConversion(t *testing.T) {
	input, output := t.TempDir(), t.TempDir()
	source := []byte("# 港\n\n潮を待つ。\n")
	if err := os.WriteFile(filepath.Join(input, "book.md"), source, 0600); err != nil {
		t.Fatal(err)
	}
	m, err := application.NewManager(t.Context(), application.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })

	serverInput, clientOutput := io.Pipe()
	clientInput, serverOutput := io.Pipe()
	finished := make(chan error, 1)
	go func() {
		finished <- Run(t.Context(), serverInput, serverOutput, m, input, output, "test")
		_ = serverOutput.Close()
	}()
	t.Cleanup(func() {
		_ = clientOutput.Close()
		_ = clientInput.Close()
		select {
		case <-finished:
		case <-time.After(5 * time.Second):
			t.Error("stdio server did not stop")
		}
	})

	decoder := json.NewDecoder(clientInput)
	transmit := func(message string) {
		t.Helper()
		if _, err := io.WriteString(clientOutput, message+"\n"); err != nil {
			t.Fatal(err)
		}
	}
	receive := func() (obj, int) {
		t.Helper()
		var reply struct {
			Error  *rpcError
			Result obj
		}
		if err := decoder.Decode(&reply); err != nil {
			t.Fatal(err)
		}
		if reply.Error != nil {
			return nil, reply.Error.Code
		}
		return reply.Result, 0
	}
	rpc := func(id int, method string, params any) (obj, int) {
		t.Helper()
		paramsJSON, err := json.Marshal(params)
		if err != nil {
			t.Fatal(err)
		}
		transmit(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":%q,"params":%s}`, id, method, paramsJSON))
		return receive()
	}

	transmit("{")
	if _, code := receive(); code != -32700 {
		t.Fatalf("parse error %d", code)
	}
	result, code := rpc(1, "initialize", obj{"protocolVersion": "2026-07-28", "capabilities": obj{}, "clientInfo": obj{"name": "test", "version": "1"}})
	if code != 0 || result["protocolVersion"] != ProtocolVersion {
		t.Fatalf("initialization %#v %d", result, code)
	}
	transmit(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	if result, code = rpc(2, "tools/list", obj{}); code != 0 || len(result["tools"].([]any)) != 10 {
		t.Fatalf("tool list %#v %d", result, code)
	}
	if _, code = rpc(2, "ping", obj{}); code != -32600 {
		t.Fatalf("duplicate request %d", code)
	}
	if _, code = rpc(3, "untitled", obj{}); code != -32601 {
		t.Fatalf("method not found %d", code)
	}

	call := func(id int, name string, args any) obj {
		t.Helper()
		reply, code := rpc(id, "tools/call", obj{"name": name, "arguments": args})
		if code != 0 {
			t.Fatalf("%s protocol returned %d", name, code)
		}
		if reply["isError"] != false {
			t.Fatalf("%s: %#v", name, reply)
		}
		return reply["structuredContent"].(map[string]any)
	}
	args := obj{"input": "book.md", "options": obj{"from": "markdown", "to": "epub"}}
	inspection := call(4, "inspect_document", obj{"input": "book.md", "options": obj{"from": "markdown"}, "offset": 1, "limit": 1})["inspection"].(map[string]any)
	if inspection["total"] != float64(2) || len(inspection["blocks"].([]any)) != 1 {
		t.Fatalf("inspection %#v", inspection)
	}
	job := call(5, "convert_document", args)
	id := job["id"]
	next := 6
	for deadline := time.Now().Add(5 * time.Second); job["state"] != "completed"; {
		if job["state"] == "failed" || job["state"] == "canceled" || time.Now().After(deadline) {
			t.Fatalf("job did not complete: %#v", job)
		}
		job = call(next, "get_job_status", obj{"id": id})
		next++
		time.Sleep(time.Millisecond)
	}
	artifact := job["artifact"].(map[string]any)
	published := call(next, "get_artifact", obj{"id": artifact["id"]})
	name := published["path"].(string)
	raw, err := os.ReadFile(filepath.Join(output, name))
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != artifact["sha256"] {
		t.Fatalf("artifact hash/result %v", err)
	}
	if _, code = rpc(next+1, "tools/call", obj{"name": "convert_document", "arguments": obj{"Input": "book.md", "options": obj{"from": "markdown", "to": "txt"}}}); code != -32602 {
		t.Fatalf("invalid schema %d", code)
	}
	reply, code := rpc(next+2, "tools/call", obj{"name": "get_artifact", "arguments": obj{"id": artifact["id"]}})
	if code != 0 || reply["isError"] != true || reply["structuredContent"].(map[string]any)["error_code"] != "conflict" {
		t.Fatalf("unsafe output replacement %#v %d", reply, code)
	}
	reply, code = rpc(next+3, "tools/call", obj{"name": "convert_document", "arguments": obj{"input": filepath.Join(input, "book.md"), "options": obj{"from": "markdown", "to": "txt"}}})
	if code != 0 || reply["isError"] != true || bytes.Contains(mustEncode(t, reply), []byte(input)) {
		t.Fatalf("absolute filename policy %#v %d", reply, code)
	}
	if err := clientOutput.Close(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(clientInput).ReadString('\n')
	if len(line) != 0 || err != io.EOF {
		t.Fatalf("stdout after EOF: %q %v", line, err)
	}
}

func mustEncode(t *testing.T, v any) []byte {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestCancellationAndSizeLimit(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s := session{active: map[string]*pending{"s:book": {cancel: cancel}}}
	s.cancelCall(json.RawMessage(`{"requestId":"book"}`))
	if ctx.Err() != context.Canceled || !s.active["s:book"].canceled {
		t.Fatal("request was not canceled")
	}
	var result bytes.Buffer
	err := serve(t.Context(), strings.NewReader(strings.Repeat(" ", maxMessage+10)), &result, service{})
	if err == nil || !strings.Contains(err.Error(), "message limit") {
		t.Fatalf("oversize message result %q: %v", result.String(), err)
	}
}

func TestShutdownWithBlockedOutput(t *testing.T) {
	serverInput, clientOutput := io.Pipe()
	clientInput, serverOutput := io.Pipe()
	defer clientOutput.Close()
	defer clientInput.Close()
	finished := make(chan error, 1)
	go func() { finished <- serve(t.Context(), serverInput, serverOutput, service{}) }()
	if _, err := io.WriteString(clientOutput, `{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"); err != nil {
		t.Fatal(err)
	}
	// Keep the response pipe unread while the input closes.
	if err := clientOutput.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocked stdout prevented EOF shutdown")
	}
}

type brokenWriter struct{}

func (brokenWriter) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

func TestOutputFailureStopsSessionWithBorrowedInputOpen(t *testing.T) {
	serverInput, clientOutput := io.Pipe()
	defer serverInput.Close()
	defer clientOutput.Close()
	// The borrowed reader intentionally has no Close operation.
	input := struct{ io.Reader }{serverInput}
	finished := make(chan error, 1)
	go func() { finished <- serve(t.Context(), input, brokenWriter{}, service{}) }()
	if _, err := io.WriteString(clientOutput, `{"jsonrpc":"2.0","id":1,"method":"ping"}`+"\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-finished:
		if err == nil || err.Error() != "MCP output write failed" {
			t.Fatalf("writer failure result: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("borrowed input held the session open after output failed")
	}
}

func TestRootsAreDisjoint(t *testing.T) {
	base := t.TempDir()
	input := filepath.Join(base, "Books")
	nested := filepath.Join(input, "Exports")
	if err := os.MkdirAll(nested, 0700); err != nil {
		t.Fatal(err)
	}
	m, err := application.NewManager(t.Context(), application.Limits{})
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	check := func(a, b string) error { return Run(t.Context(), strings.NewReader(""), io.Discard, m, a, b, "test") }
	if err := check(input, t.TempDir()); err != nil {
		t.Fatalf("sibling roots %v", err)
	}
	for _, pair := range [][2]string{{input, nested}, {nested, input}, {input, input}} {
		if err := check(pair[0], pair[1]); err == nil {
			t.Fatal("accepted overlapping roots")
		}
	}
	alias := filepath.Join(base, "books", "Exports")
	if _, err := os.Stat(alias); err == nil {
		if err := check(input, alias); err == nil {
			t.Fatal("accepted a case-normalized descendant")
		}
	}
}

func FuzzRequest(f *testing.F) {
	f.Add([]byte(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
	f.Add([]byte(`{"jsonrpc":"2.0","method":"tools/list","params":{}}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > maxMessage {
			return
		}
		var req request
		if err := decodeObject(data, &req); err != nil {
			return
		}
		if id, ok := requestID(req.ID); ok && id == "" {
			t.Fatal("accepted ID without key")
		}
		var call callParams
		if decodeObject(req.Params, &call) == nil {
			if tool, ok := findTool(call.Name); ok {
				_ = validArguments(call.Arguments, tool.InputSchema)
			}
		}
	})
}
