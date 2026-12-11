// Command coding-agent is a minimal coding agent, built step by step.
package main

import (
	"bufio"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

// Message is the part of a chat message that we build or read ourselves.
type Message struct {
	Role       string     `json:"role"` // "user", "assistant" or "tool"
	Content    string     `json:"content"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`   // set by the model
	ToolCallID string     `json:"tool_call_id,omitempty"` // set on tool results
}

// ToolCall is the model asking for a tool to be run.
type ToolCall struct {
	ID       string `json:"id"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"` // a JSON object encoded as a string
	} `json:"function"`
}

// maxSteps stops a model that keeps asking for tools.
const maxSteps = 10

// completer is anything that can answer a conversation.
type completer interface {
	Complete(history []json.RawMessage) (json.RawMessage, error)
}

func main() {
	verbose := flag.Bool("verbose", false, "print raw requests and responses to stderr")
	flag.Parse()

	client, err := NewClient(os.Getenv)
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
	scanner := bufio.NewScanner(os.Stdin)
	bash := newBashTool(func(command string) bool { return confirm(scanner, os.Stdout, command) })
	client.Tools = []Tool{readFile, listFiles, bash, editFile, codeSearch}
	if *verbose {
		client.Verbose = os.Stderr
	}

	if err := chat(scanner, os.Stdout, client, client.Tools); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// confirm asks the user to approve a command. Anything but "y" or "yes" is a no,
// and so is the end of the input.
func confirm(scanner *bufio.Scanner, out io.Writer, command string) bool {
	fmt.Fprintf(out, "Run this command? [y/N]\n  %s\n> ", command)
	if !scanner.Scan() {
		return false
	}
	answer := strings.ToLower(strings.TrimSpace(scanner.Text()))
	return answer == "y" || answer == "yes"
}

// chat reads user input line by line and prints the model's reply to each one,
// until the input ends or the user types "exit" or "quit".
func chat(scanner *bufio.Scanner, out io.Writer, llm completer, tools []Tool) error {
	// The model keeps no memory: the whole history is sent on every turn.
	var history []json.RawMessage

	fmt.Fprintln(out, "Chat started. Type 'exit' or press Ctrl-D to leave.")
	for {
		fmt.Fprint(out, "You: ")
		if !scanner.Scan() {
			fmt.Fprintln(out)
			return scanner.Err()
		}

		input := strings.TrimSpace(scanner.Text())
		switch input {
		case "":
			continue
		case "exit", "quit":
			return nil
		}

		updated, err := turn(out, llm, tools, history, input)
		if err != nil {
			// The failed turn is left out of the history, so it can be retried.
			fmt.Fprintln(out, "Error:", err)
			continue
		}
		history = updated
	}
}

// turn answers one user message. It calls the model, runs the tools it asks
// for and sends the results back, until the model replies without tool calls.
// It returns the history including everything said during the turn.
func turn(out io.Writer, llm completer, tools []Tool, history []json.RawMessage, input string) ([]json.RawMessage, error) {
	user, err := json.Marshal(Message{Role: "user", Content: input})
	if err != nil {
		return nil, err
	}
	history = append(history, user)

	for range maxSteps {
		fmt.Fprintln(out, "(waiting for the model, Ctrl-C to quit)")
		raw, err := llm.Complete(history)
		if err != nil {
			return nil, err
		}
		history = append(history, raw)

		var reply Message
		if err := json.Unmarshal(raw, &reply); err != nil {
			return nil, fmt.Errorf("unreadable reply: %w", err)
		}
		if reply.Content != "" {
			fmt.Fprintln(out, "Agent:", reply.Content)
		}
		if len(reply.ToolCalls) == 0 {
			return history, nil
		}

		// Every tool call needs its own result before the next request.
		for _, call := range reply.ToolCalls {
			fmt.Fprintf(out, "Tool: %s %s\n", call.Function.Name, call.Function.Arguments)
			result, err := json.Marshal(Message{
				Role:       "tool",
				ToolCallID: call.ID,
				Content:    runTool(tools, call.Function.Name, call.Function.Arguments),
			})
			if err != nil {
				return nil, err
			}
			history = append(history, result)
		}
	}
	return nil, fmt.Errorf("stopped after %d model calls without a final answer", maxSteps)
}
