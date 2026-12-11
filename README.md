# coding-agent

A minimal coding agent, built step by step to study how to work with LLMs on coding tasks.
It follows the stages of [how-to-build-a-coding-agent](https://github.com/ghuntley/how-to-build-a-coding-agent).

Current step: the model can also search file contents.

## Setup

Install [ripgrep](https://github.com/BurntSushi/ripgrep) for the `code_search` tool: `brew install ripgrep`.

Create a key at [AI Studio](https://aistudio.google.com/apikey) and export it:

```sh
export GEMINI_API_KEY=...
```

Free-tier data is used to improve Google's products, so don't send private code.

| Variable | Default |
|---|---|
| `GEMINI_API_KEY` | required |
| `LLM_MODEL` | `gemini-3.8-flash` |
| `LLM_BASE_URL` | `https://generativelanguage.googleapis.com/v1beta/openai/` |

## Run

```sh
go run .            # chat
go run . -verbose   # also print the raw requests and responses
```

Type `exit`, `quit` or press Ctrl-D to leave.

## Test

```sh
go test ./...
```

The tests use a local fake server, so they need no key.

## Steps

| Tag | Adds |
|---|---|
| `00-chat-loop` | terminal chat loop, no model |
| `01-chat` | chat with the model over `net/http` |
| `02-read` | `read_file` tool and the tool loop |
| `03-list` | `list_files` tool |
| `04-bash` | `bash` tool, each command approved by you |
| `05-edit` | `edit_file` tool |
| `06-search` | `code_search` tool, using ripgrep |

## Tools

| Tool | What it does |
|---|---|
| `read_file` | reads a file inside the directory the agent runs in, up to 100 KB |
| `list_files` | lists a directory recursively, skipping `.git`, up to 500 entries |
| `bash` | runs a command after you answer `y`; stops after 30 seconds, keeps 10 KB of output, hides `GEMINI_API_KEY` from it |
| `edit_file` | replaces text that appears exactly once, or creates a new file; stays inside the working directory and asks no approval |
| `code_search` | searches file contents with ripgrep (case-insensitive by default), up to 50 matches |

The `bash` tool is not sandboxed: an approved command can change or delete anything you can.
Read each command before answering, and run the agent in a folder where nothing important can be harmed.

Whatever the model reads is sent to Google, so run the agent only where the files are not private.
