package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
)

// maxFileSize keeps a single read from flooding the conversation.
const maxFileSize = 100 * 1024

// Tool is something the model can ask the program to run.
type Tool struct {
	Name        string
	Description string          // tells the model when to use the tool
	Parameters  json.RawMessage // JSON Schema of the arguments
	Run         func(arguments string) (string, error)
}

var readFile = Tool{
	Name:        "read_file",
	Description: "Read the contents of a file in the working directory. Use a relative path.",
	Parameters: json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "Relative path of the file"}
		},
		"required": ["path"]
	}`),
	Run: runReadFile,
}

func runReadFile(arguments string) (string, error) {
	var args struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal([]byte(arguments), &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.Path == "" {
		return "", errors.New("path is required")
	}

	// os.Root refuses paths and symlinks that lead outside the directory.
	root, err := os.OpenRoot(".")
	if err != nil {
		return "", err
	}
	defer root.Close()

	file, err := root.Open(args.Path)
	if err != nil {
		return "", err
	}
	defer file.Close()

	data, err := io.ReadAll(io.LimitReader(file, maxFileSize+1))
	if err != nil {
		return "", err
	}
	if len(data) > maxFileSize {
		return "", fmt.Errorf("file is larger than %d bytes", maxFileSize)
	}
	return string(data), nil
}

// runTool runs the named tool. Failures are returned as text, so the model
// can read them and try something else.
func runTool(tools []Tool, name, arguments string) string {
	for _, tool := range tools {
		if tool.Name != name {
			continue
		}
		result, err := tool.Run(arguments)
		if err != nil {
			return "error: " + err.Error()
		}
		return result
	}
	return "error: unknown tool " + name
}
