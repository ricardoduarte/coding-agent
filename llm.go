package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultBaseURL = "https://generativelanguage.googleapis.com/v1beta/openai/"
	defaultModel   = "gemini-3.8-flash"
)

// Client calls an OpenAI-compatible chat completions endpoint.
type Client struct {
	BaseURL string
	APIKey  string
	Model   string
	HTTP    *http.Client
	Tools   []Tool    // offered to the model on every request
	Verbose io.Writer // when set, receives the raw requests and responses
}

// NewClient builds a Client from environment variables, read through getenv.
func NewClient(getenv func(string) string) (*Client, error) {
	c := &Client{
		BaseURL: getenv("LLM_BASE_URL"),
		APIKey:  getenv("GEMINI_API_KEY"),
		Model:   getenv("LLM_MODEL"),
		HTTP:    &http.Client{Timeout: 2 * time.Minute},
	}
	if c.APIKey == "" {
		return nil, errors.New("GEMINI_API_KEY is not set; create a key at https://aistudio.google.com/apikey")
	}
	if c.BaseURL == "" {
		c.BaseURL = defaultBaseURL
	}
	if c.Model == "" {
		c.Model = defaultModel
	}
	return c, nil
}

// request is the body sent to the endpoint.
type request struct {
	Model    string            `json:"model"`
	Messages []json.RawMessage `json:"messages"`
	Tools    []toolDefinition  `json:"tools,omitempty"`
}

// toolDefinition is how a tool is described to the model.
type toolDefinition struct {
	Type     string `json:"type"` // always "function"
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

// response holds the parts of the reply that we read.
type response struct {
	Choices []struct {
		Message      json.RawMessage `json:"message"`
		FinishReason string          `json:"finish_reason"`
	} `json:"choices"`
}

// Complete sends the whole conversation and returns the assistant's message
// exactly as received, so it can go back into the history unchanged.
func (c *Client) Complete(history []json.RawMessage) (json.RawMessage, error) {
	payload := request{Model: c.Model, Messages: history}
	for _, tool := range c.Tools {
		def := toolDefinition{Type: "function"}
		def.Function.Name = tool.Name
		def.Function.Description = tool.Description
		def.Function.Parameters = tool.Parameters
		payload.Tools = append(payload.Tools, def)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode request: %w", err)
	}
	url := strings.TrimSuffix(c.BaseURL, "/") + "/chat/completions"
	c.dump("request to "+url, body)

	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	start := time.Now()
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()

	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	c.dump(fmt.Sprintf("response %s after %s", res.Status, time.Since(start).Round(time.Millisecond)), data)

	if res.StatusCode == http.StatusTooManyRequests {
		return nil, fmt.Errorf("rate limit reached, wait and try again: %s", data)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("API returned %s: %s", res.Status, data)
	}

	var parsed response
	if err := json.Unmarshal(data, &parsed); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if len(parsed.Choices) == 0 || len(parsed.Choices[0].Message) == 0 {
		return nil, fmt.Errorf("response has no message: %s", data)
	}
	return parsed.Choices[0].Message, nil
}

// dump pretty-prints a JSON payload when verbose output is on.
func (c *Client) dump(title string, data []byte) {
	if c.Verbose == nil {
		return
	}
	var pretty bytes.Buffer
	if json.Indent(&pretty, data, "", "  ") != nil {
		pretty.Reset()
		pretty.Write(data)
	}
	fmt.Fprintf(c.Verbose, "--- %s ---\n%s\n", title, pretty.String())
}
