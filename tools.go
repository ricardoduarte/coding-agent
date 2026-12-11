package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"strings"
	"time"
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

// maxEntries keeps a large tree from flooding the conversation.
const maxEntries = 500

var listFiles = Tool{
	Name:        "list_files",
	Description: "List files and directories, recursively. Directories end with a slash. Use it to find out which files exist.",
	Parameters: json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "Relative directory to list. Defaults to the working directory."}
		}
	}`),
	Run: runListFiles,
}

func runListFiles(arguments string) (string, error) {
	var args struct {
		Path string `json:"path"`
	}
	// Every argument is optional, so there may be nothing to decode.
	if arguments != "" {
		if err := json.Unmarshal([]byte(arguments), &args); err != nil {
			return "", fmt.Errorf("invalid arguments: %w", err)
		}
	}
	dir := path.Clean(args.Path) // "" becomes "."

	root, err := os.OpenRoot(".")
	if err != nil {
		return "", err
	}
	defer root.Close()

	info, err := root.Stat(dir)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", dir)
	}

	var entries []string
	truncated := false
	err = fs.WalkDir(root.FS(), dir, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name == dir {
			return nil
		}
		if entry.IsDir() && entry.Name() == ".git" {
			return fs.SkipDir
		}
		if len(entries) == maxEntries {
			truncated = true
			return fs.SkipAll
		}
		if entry.IsDir() {
			name += "/"
		}
		entries = append(entries, name)
		return nil
	})
	if err != nil {
		return "", err
	}

	if len(entries) == 0 {
		return "(empty directory)", nil
	}
	result := strings.Join(entries, "\n")
	if truncated {
		result += fmt.Sprintf("\n(only the first %d entries are shown)", maxEntries)
	}
	return result, nil
}

var editFile = Tool{
	Name: "edit_file",
	Description: `Edit a text file in the working directory by replacing old_str with new_str.
old_str must match the file exactly, including whitespace, and must appear exactly once;
include a few surrounding lines if needed to make it unique. old_str and new_str must differ.
To create a new file, leave old_str empty and put the whole content in new_str; this fails if the file already exists.
Read the file first so that old_str is exact.`,
	Parameters: json.RawMessage(`{
		"type": "object",
		"properties": {
			"path":    {"type": "string", "description": "Relative path of the file"},
			"old_str": {"type": "string", "description": "Exact text to replace; empty to create the file"},
			"new_str": {"type": "string", "description": "Text to put in its place"}
		},
		"required": ["path", "old_str", "new_str"]
	}`),
	Run: runEditFile,
}

func runEditFile(arguments string) (string, error) {
	var args struct {
		Path   string `json:"path"`
		OldStr string `json:"old_str"`
		NewStr string `json:"new_str"`
	}
	if err := json.Unmarshal([]byte(arguments), &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.Path == "" {
		return "", errors.New("path is required")
	}
	if args.OldStr == args.NewStr {
		return "", errors.New("old_str and new_str must be different")
	}

	// os.Root refuses paths and symlinks that lead outside the directory.
	root, err := os.OpenRoot(".")
	if err != nil {
		return "", err
	}
	defer root.Close()

	if args.OldStr == "" {
		return createFile(root, args.Path, args.NewStr)
	}

	info, err := root.Stat(args.Path)
	if err != nil {
		return "", err
	}
	if info.Size() > maxFileSize {
		return "", fmt.Errorf("file is larger than %d bytes", maxFileSize)
	}
	data, err := root.ReadFile(args.Path)
	if err != nil {
		return "", err
	}

	content := string(data)
	switch count := strings.Count(content, args.OldStr); count {
	case 0:
		return "", errors.New("old_str was not found in the file; read the file again and copy the text exactly")
	case 1:
	default:
		return "", fmt.Errorf("old_str appears %d times; include more surrounding lines so it matches once", count)
	}

	// WriteFile keeps the permissions of an existing file.
	if err := root.WriteFile(args.Path, []byte(strings.Replace(content, args.OldStr, args.NewStr, 1)), 0o644); err != nil {
		return "", err
	}
	return "OK: edited " + args.Path, nil
}

// createFile writes a new file, creating its directories, and never overwrites.
func createFile(root *os.Root, name, content string) (string, error) {
	if dir := path.Dir(name); dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return "", err
		}
	}
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", fmt.Errorf("%s already exists; use old_str to edit it", name)
		}
		return "", err
	}
	defer file.Close()
	if _, err := file.WriteString(content); err != nil {
		return "", err
	}
	return "OK: created " + name, nil
}

// maxMatches keeps a broad search from flooding the conversation.
const maxMatches = 50

var codeSearch = Tool{
	Name: "code_search",
	Description: `Search file contents with ripgrep and return matching lines as file:line:text.
The pattern is a regular expression. Searches are case-insensitive unless case_sensitive is true.
Hidden files and files ignored by .gitignore are skipped. Use list_files to find files by name instead.`,
	Parameters: json.RawMessage(`{
		"type": "object",
		"properties": {
			"pattern":        {"type": "string",  "description": "Regular expression to search for"},
			"path":           {"type": "string",  "description": "Relative file or directory to search. Defaults to the working directory."},
			"file_type":      {"type": "string",  "description": "Only search this ripgrep file type, such as go, js, py or md"},
			"case_sensitive": {"type": "boolean", "description": "Match upper and lower case exactly. Defaults to false."}
		},
		"required": ["pattern"]
	}`),
	Run: runCodeSearch,
}

func runCodeSearch(arguments string) (string, error) {
	var args struct {
		Pattern       string `json:"pattern"`
		Path          string `json:"path"`
		FileType      string `json:"file_type"`
		CaseSensitive bool   `json:"case_sensitive"`
	}
	if err := json.Unmarshal([]byte(arguments), &args); err != nil {
		return "", fmt.Errorf("invalid arguments: %w", err)
	}
	if args.Pattern == "" {
		return "", errors.New("pattern is required")
	}
	rg, err := exec.LookPath("rg")
	if err != nil {
		return "", errors.New("ripgrep (rg) is not installed; install it, for example with: brew install ripgrep")
	}

	// os.Root refuses paths and symlinks that lead outside the directory.
	root, err := os.OpenRoot(".")
	if err != nil {
		return "", err
	}
	defer root.Close()
	target := path.Clean(args.Path) // "" becomes "."
	if _, err := root.Stat(target); err != nil {
		return "", err
	}

	// "-e" and "--" make sure that the pattern and the path are never read as options.
	rgArgs := []string{"--line-number", "--with-filename", "--no-heading", "--color=never", "--max-columns=300"}
	if !args.CaseSensitive {
		rgArgs = append(rgArgs, "--ignore-case")
	}
	if args.FileType != "" {
		rgArgs = append(rgArgs, "--type="+args.FileType)
	}
	rgArgs = append(rgArgs, "-e", args.Pattern, "--", target)

	ctx, cancel := context.WithTimeout(context.Background(), bashTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, rg, rgArgs...)
	cmd.Env = withoutSecrets(os.Environ())
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err = cmd.Run()
	var exit *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return "", fmt.Errorf("search stopped after %s", bashTimeout)
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return "No matches found", nil // rg exits with 1 when nothing matches
	case err != nil:
		return "", fmt.Errorf("rg failed: %s", strings.TrimSpace(stderr.String()+" "+err.Error()))
	}

	lines := strings.Split(strings.TrimRight(stdout.String(), "\n"), "\n")
	if len(lines) > maxMatches {
		return strings.Join(lines[:maxMatches], "\n") +
			fmt.Sprintf("\n(showing the first %d of %d matches; narrow the search with path, file_type or a more specific pattern)", maxMatches, len(lines)), nil
	}
	return strings.Join(lines, "\n"), nil
}

// maxOutput keeps one command's output from flooding the conversation.
const maxOutput = 10 * 1024

// bashTimeout is a variable so that tests can shorten it.
var bashTimeout = 30 * time.Second

// newBashTool builds the bash tool. The program does not run a command until
// confirm approves it: the model chooses the command, you choose whether it runs.
func newBashTool(confirm func(command string) bool) Tool {
	return Tool{
		Name:        "bash",
		Description: "Run a bash command in the working directory and return its output and exit status. The user must approve each command.",
		Parameters: json.RawMessage(`{
			"type": "object",
			"properties": {
				"command": {"type": "string", "description": "The bash command to run"}
			},
			"required": ["command"]
		}`),
		Run: func(arguments string) (string, error) {
			var args struct {
				Command string `json:"command"`
			}
			if err := json.Unmarshal([]byte(arguments), &args); err != nil {
				return "", fmt.Errorf("invalid arguments: %w", err)
			}
			if strings.TrimSpace(args.Command) == "" {
				return "", errors.New("command is required")
			}
			if !confirm(args.Command) {
				return "", errors.New("the user declined to run this command")
			}
			return runBash(args.Command), nil
		},
	}
}

// runBash runs a command and returns its output followed by how it ended.
// A failing command is a normal result: the model can read it and react.
func runBash(command string) string {
	ctx, cancel := context.WithTimeout(context.Background(), bashTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "bash", "-c", command)
	cmd.Env = withoutSecrets(os.Environ())
	cmd.WaitDelay = time.Second // do not wait for background processes holding the pipe
	var output bytes.Buffer
	cmd.Stdout = &output // stdin stays empty, so the command cannot read your typing
	cmd.Stderr = &output
	err := cmd.Run()

	text := output.String()
	if len(text) > maxOutput {
		text = text[:maxOutput] + fmt.Sprintf("\n(output cut after %d bytes)", maxOutput)
	}
	switch {
	case ctx.Err() != nil:
		return text + fmt.Sprintf("\n[stopped after %s]", bashTimeout)
	case err != nil:
		return text + fmt.Sprintf("\n[%s]", err)
	}
	return text + "\n[exit status 0]"
}

// withoutSecrets drops the API key, so a command cannot print it and send it to the model.
func withoutSecrets(env []string) []string {
	var kept []string
	for _, entry := range env {
		if !strings.HasPrefix(entry, "GEMINI_API_KEY=") {
			kept = append(kept, entry)
		}
	}
	return kept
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
