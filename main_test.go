package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
	if err := chat(strings.NewReader("one\ntwo\nthree\nexit\n"), &out, client); err != nil {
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
