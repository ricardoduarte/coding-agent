// Command coding-agent is a minimal coding agent, built step by step.
package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strings"
)

// Message is one turn of the conversation.
type Message struct {
	Role    string // "user" or "assistant"
	Content string
}

func main() {
	if err := chat(os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// chat reads user input line by line and prints a reply to each one,
// until the input ends or the user types "exit" or "quit".
func chat(in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	var history []Message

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

		history = append(history, Message{Role: "user", Content: input})

		reply, err := respond(history)
		if err != nil {
			return err
		}
		history = append(history, Message{Role: "assistant", Content: reply})

		fmt.Fprintln(out, "Agent:", reply)
	}
}

// respond is a stand-in for the model: it receives the whole conversation,
// as an LLM would, and echoes the last message.
func respond(history []Message) (string, error) {
	last := history[len(history)-1]
	return fmt.Sprintf("you said %q (messages in history: %d)", last.Content, len(history)), nil
}
