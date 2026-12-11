# coding-agent

A minimal coding agent, built step by step to study how to work with LLMs on coding tasks.
It follows the stages of [how-to-build-a-coding-agent](https://github.com/ghuntley/how-to-build-a-coding-agent).

Current step: the model can list and read files.

## Setup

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

## Tools

| Tool | What it does |
|---|---|
| `read_file` | reads a file inside the directory the agent runs in, up to 100 KB |
| `list_files` | lists a directory recursively, skipping `.git`, up to 500 entries |

Whatever the model reads is sent to Google, so run the agent only where the files are not private.
