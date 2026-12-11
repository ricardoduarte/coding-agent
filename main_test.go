package main

import (
	"bufio"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestChat(t *testing.T) {
	var requests []request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-key" {
			t.Errorf("Authorization = %q", got)
		}
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		requests = append(requests, req)

		// The second call fails, as a rate limit would.
		if len(requests) == 2 {
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"hi","extra":"keep me"}}]}`)
	}))
	defer server.Close()

	env := map[string]string{"GEMINI_API_KEY": "test-key", "LLM_BASE_URL": server.URL + "/"}
	client, err := NewClient(func(key string) string { return env[key] })
	if err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := chat(bufio.NewScanner(strings.NewReader("one\ntwo\nthree\nexit\n")), &out, client, nil); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(out.String(), "Agent: hi") || !strings.Contains(out.String(), "rate limit") {
		t.Errorf("unexpected output:\n%s", out.String())
	}
	if len(requests) != 3 {
		t.Fatalf("got %d requests, want 3", len(requests))
	}
	// Third request: "one", the reply and "three". The failed "two" is dropped.
	last := requests[2].Messages
	if len(last) != 3 {
		t.Fatalf("got %d messages, want 3", len(last))
	}
	if !strings.Contains(string(last[1]), `"extra":"keep me"`) {
		t.Errorf("assistant message was not sent back unchanged: %s", last[1])
	}
}

func TestNewClientNeedsKey(t *testing.T) {
	if _, err := NewClient(func(string) string { return "" }); err == nil {
		t.Fatal("expected an error without GEMINI_API_KEY")
	}
}

func TestToolLoop(t *testing.T) {
	var requests []request
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		requests = append(requests, req)

		if len(requests) == 1 {
			io.WriteString(w, `{"choices":[{"message":{"role":"assistant","tool_calls":[{"id":"call-1","type":"function","function":{"name":"read_file","arguments":"{\"path\":\"go.mod\"}"},"extra_content":{"google":{"thought_signature":"sig"}}}]}}]}`)
			return
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"done"}}]}`)
	}))
	defer server.Close()

	client := &Client{BaseURL: server.URL, HTTP: server.Client(), Tools: []Tool{readFile}}
	var out strings.Builder
	if err := chat(bufio.NewScanner(strings.NewReader("read go.mod\n")), &out, client, client.Tools); err != nil {
		t.Fatal(err)
	}

	if len(requests) != 2 {
		t.Fatalf("got %d requests, want 2", len(requests))
	}
	if len(requests[0].Tools) != 1 || requests[0].Tools[0].Function.Name != "read_file" {
		t.Errorf("tool was not offered: %+v", requests[0].Tools)
	}
	// The second request holds the question, the tool call and the result.
	messages := requests[1].Messages
	if len(messages) != 3 {
		t.Fatalf("got %d messages, want 3", len(messages))
	}
	if !strings.Contains(string(messages[1]), `"thought_signature":"sig"`) {
		t.Errorf("tool call was not sent back unchanged: %s", messages[1])
	}
	var result Message
	if err := json.Unmarshal(messages[2], &result); err != nil {
		t.Fatal(err)
	}
	if result.Role != "tool" || result.ToolCallID != "call-1" || !strings.Contains(result.Content, "module ") {
		t.Errorf("unexpected tool result: %+v", result)
	}
	if !strings.Contains(out.String(), "Agent: done") {
		t.Errorf("unexpected output:\n%s", out.String())
	}
}

func TestReadFileErrors(t *testing.T) {
	tools := []Tool{readFile}
	for _, arguments := range []string{`{"path":"../outside"}`, `{"path":"/etc/hosts"}`, `{"path":"missing"}`, `{}`, `nonsense`} {
		if got := runTool(tools, "read_file", arguments); !strings.HasPrefix(got, "error: ") {
			t.Errorf("%s: got %q, want an error", arguments, got)
		}
	}
}

func TestListFiles(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, dir := range []string{"sub", ".git"} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a.txt", "sub/b.txt", ".git/config"} {
		if err := os.WriteFile(name, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}

	tools := []Tool{listFiles}
	for arguments, want := range map[string]string{
		"":                  "a.txt\nsub/\nsub/b.txt",
		`{}`:                "a.txt\nsub/\nsub/b.txt",
		`{"path":"./sub/"}`: "sub/b.txt",
	} {
		if got := runTool(tools, "list_files", arguments); got != want {
			t.Errorf("%q: got %q, want %q", arguments, got, want)
		}
	}
	for _, arguments := range []string{`{"path":".."}`, `{"path":"/etc"}`, `{"path":"a.txt"}`, `{"path":"missing"}`} {
		if got := runTool(tools, "list_files", arguments); !strings.HasPrefix(got, "error: ") {
			t.Errorf("%s: got %q, want an error", arguments, got)
		}
	}
}

func TestBash(t *testing.T) {
	var asked []string
	approve := true
	tool := newBashTool(func(command string) bool {
		asked = append(asked, command)
		return approve
	})
	tools := []Tool{tool}
	run := func(command string) string {
		arguments, _ := json.Marshal(map[string]string{"command": command})
		return runTool(tools, "bash", string(arguments))
	}

	if got := run("echo hi"); got != "hi\n\n[exit status 0]" {
		t.Errorf("success: got %q", got)
	}
	if got := run("echo oops >&2; exit 3"); got != "oops\n\n[exit status 3]" {
		t.Errorf("failure: got %q", got)
	}

	t.Setenv("GEMINI_API_KEY", "secret")
	if got := run(`echo "[$GEMINI_API_KEY]"`); strings.Contains(got, "secret") {
		t.Errorf("the API key leaked: %q", got)
	}

	old := bashTimeout
	bashTimeout = 200 * time.Millisecond
	defer func() { bashTimeout = old }()
	if got := run("sleep 5"); !strings.Contains(got, "stopped after") {
		t.Errorf("timeout: got %q", got)
	}

	approve = false
	if got := run("touch should-not-exist"); !strings.HasPrefix(got, "error: ") {
		t.Errorf("declined: got %q", got)
	}
	if _, err := os.Stat("should-not-exist"); err == nil {
		os.Remove("should-not-exist")
		t.Error("a declined command was run")
	}
	if len(asked) != 5 {
		t.Errorf("asked %d times, want 5: %v", len(asked), asked)
	}
}

func TestConfirm(t *testing.T) {
	scanner := bufio.NewScanner(strings.NewReader("y\nYES\nn\n\nmaybe\n"))
	var out strings.Builder
	for i, want := range []bool{true, true, false, false, false, false} { // the last answer is the end of input
		if got := confirm(scanner, &out, "ls"); got != want {
			t.Errorf("answer %d: got %v, want %v", i, got, want)
		}
	}
}

func TestEditFile(t *testing.T) {
	t.Chdir(t.TempDir())
	tools := []Tool{editFile}
	edit := func(path, oldStr, newStr string) string {
		arguments, _ := json.Marshal(map[string]string{"path": path, "old_str": oldStr, "new_str": newStr})
		return runTool(tools, "edit_file", string(arguments))
	}
	content := func(path string) string {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	if got := edit("dir/new.txt", "", "one\ntwo\ntwo\n"); got != "OK: created dir/new.txt" {
		t.Fatalf("create: got %q", got)
	}
	if got := edit("dir/new.txt", "", "again"); !strings.Contains(got, "already exists") || content("dir/new.txt") != "one\ntwo\ntwo\n" {
		t.Errorf("create over existing file: got %q", got)
	}

	if got := edit("dir/new.txt", "one", "1"); got != "OK: edited dir/new.txt" || content("dir/new.txt") != "1\ntwo\ntwo\n" {
		t.Errorf("edit: got %q, content %q", got, content("dir/new.txt"))
	}
	for name, got := range map[string]string{
		"not found": edit("dir/new.txt", "three", "3"),
		"ambiguous": edit("dir/new.txt", "two", "2"),
		"same text": edit("dir/new.txt", "1", "1"),
		"missing":   edit("nope.txt", "a", "b"),
		"outside":   edit("../outside.txt", "", "x"),
		"absolute":  edit("/tmp/outside.txt", "", "x"),
		"no path":   edit("", "a", "b"),
	} {
		if !strings.HasPrefix(got, "error: ") {
			t.Errorf("%s: got %q, want an error", name, got)
		}
	}
	if content("dir/new.txt") != "1\ntwo\ntwo\n" {
		t.Errorf("a failed edit changed the file: %q", content("dir/new.txt"))
	}
}
