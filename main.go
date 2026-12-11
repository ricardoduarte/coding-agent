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
	Role    string `json:"role"` // "user" or "assistant"
	Content string `json:"content"`
}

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
	if *verbose {
		client.Verbose = os.Stderr
	}

	if err := chat(os.Stdin, os.Stdout, client); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// chat reads user input line by line and prints the model's reply to each one,
// until the input ends or the user types "exit" or "quit".
func chat(in io.Reader, out io.Writer, llm completer) error {
	scanner := bufio.NewScanner(in)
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

		user, err := json.Marshal(Message{Role: "user", Content: input})
		if err != nil {
			return err
		}

		fmt.Fprintln(out, "(waiting for the model, Ctrl-C to quit)")
		raw, err := llm.Complete(append(history, user))
		if err != nil {
			// The failed turn is left out of the history, so it can be retried.
			fmt.Fprintln(out, "Error:", err)
			continue
		}

		var reply Message
		if err := json.Unmarshal(raw, &reply); err != nil {
			fmt.Fprintln(out, "Error: unreadable reply:", err)
			continue
		}
		history = append(history, user, raw)

		fmt.Fprintln(out, "Agent:", reply.Content)
	}
}
