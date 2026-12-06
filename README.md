# ai-web ⚡

A self-hosted, ultra-lightweight, high-speed AI chat web app written in **Go**. It has a **minimal, futuristic** interface (obsidian void, hairline borders, zero text bloat, no icon clutter), zero-buffering streaming (SSE), and a very small server footprint (~15–50 MB RAM).

---

## ✨ Features

- **Single standalone binary**: all static files (HTML, CSS, JS) are embedded into the Go binary. No Node.js, `npm`, `node_modules`, or `pm2` required.
- **Developer mode (live reload, zero rebuild)**:
  - Static files are served straight from disk (`static/`), so CSS, HTML, or JS edits show up immediately **without rebuilding or restarting**.
  - **Automatic live reload via SSE**: saving a file in `static/` reloads the browser automatically.
- **Instant, zero buffering**: Server-Sent Events are sent through an unbuffered HTTP flusher (`X-Accel-Buffering: no` + `flusher.Flush()`), so tokens appear the moment they arrive.
- **Minimal, futuristic design**:
  - Thin 1px hairline borders with low opacity (`rgba(255, 255, 255, 0.05)`).
  - Slim, elegant typography (`font-weight: 400` / `450`, no heavy bold text or oversized headings).
  - Dark obsidian background (`#060709`) with an electric cyan accent (`#00e5ff`).
  - No icon clutter.
  - Clean Markdown rendering with code blocks and one-click copy.
- **Multiple provider formats**:
  - OpenAI-compatible (OpenAI, Groq, DeepSeek, OpenRouter, Ollama, etc.)
  - Google Gemini (`generativelanguage.googleapis.com`)
  - Anthropic (Claude Messages API)
  - Local AI (self-hosted RAG server with `/api/v1/chat/stream`, no API key needed)
- **Smart auto-routing**: detects the required capability (image/audio/document attachments or text keywords) and picks the best-matching model from the database.
- **Central PostgreSQL storage**: tables `models`, `chats`, `messages`, `users`, `sessions`, `api_keys`.
- **Secure authentication**:
  - `scrypt` password hashing.
  - HttpOnly session cookies with sliding expiration.
- **External & terminal access (API keys)**:
  - Create and manage API keys from the web UI for use with `curl`, terminal scripts, or bots.

---

## 🚀 Getting Started

### 1. Configure

Copy the example environment file and fill in your values:

```bash
cp .env.example .env
```

| Variable            | Description                                              | Default                  |
| ------------------- | -------------------------------------------------------- | ------------------------ |
| `DATABASE_URL`      | PostgreSQL connection string                             | local Postgres           |
| `PORT`              | HTTP port                                                | `3000`                   |
| `PUBLIC_URL`        | Public base URL, shown in the curl snippet               | `http://localhost:$PORT` |
| `AUTH_USERNAME`     | Owner account username                                   | `admin`                  |
| `AUTH_PASSWORD`     | Owner account password (**required**)                    | —                        |
| `SESSION_TTL_HOURS` | Session lifetime in hours                                | `168`                    |
| `COOKIE_SECURE`     | Set to `1` when served over HTTPS                        | `0`                      |

`.env` is read from the current directory or its parent. Real environment variables take precedence over `.env`.

### 2. Run the server

```bash
./ai-web
```

The server listens on port 3000 by default (override with `PORT=3005 ./ai-web`).

### 3. Development mode (live reload)

Dev mode turns on automatically whenever the `static/` folder is present next to the binary or in the working directory.
- Edit `static/css/style.css`, `static/index.html`, or `static/js/app.js`.
- Save the file.
- The browser **reloads automatically** with the latest changes, with no rebuild or server restart.

---

## 🛠️ Building for Production

To bundle all static files into a single self-contained binary:

```bash
go build -o ai-web .
```

The resulting `ai-web` executable contains the whole web app and runs without any external files.

---

## 🔌 Calling the API from a Terminal (curl)

Create an API key in the **API Keys** menu, then:

```bash
curl -N -X POST http://localhost:3000/api/chat \
  -H "Api-Key: aih_..." \
  -H "Content-Type: application/json" \
  -d '{"conversationId":"my-terminal","messages":[{"role":"user","content":"Hello"}]}'
```

- `conversationId` (optional, also accepted as `conversation_id`): reuse the same value to continue a conversation. Send **only the new message**; the server loads the history from the database and saves the reply.
- Without `conversationId`, a request authenticated with an API key automatically starts a new conversation. Its ID is returned in the `conversation` and `done` SSE events and in the `X-Conversation-Id` header.
- `"store": false`: answer without saving anything (for callers that keep their own history, such as Fleet using ai-web as a model provider).
- Conversations started from curl also appear in the **History** list in the web UI.
- `model` (optional): a model ID, or empty / `"auto"` for auto-routing.

The URL in the curl example shown in the API Keys menu comes from `PUBLIC_URL` in `.env` (default `http://localhost:$PORT`).

---

## 🏠 Using a Local AI (RAG server)

In the **Models** menu, add a model with API Format **Local AI**:

- **Base URL**: the server root or one of its chat endpoints, e.g. `http://100.97.96.118:8000`. Request options go in the query string:
  `http://100.97.96.118:8000?mode=general&reply_language=en`
  Supported options: `mode` (`hybrid` / `memory` / `general`), `reply_language` (`auto` / `id` / `en`), `agent_id`, `top_k`, `source_id`, `language`.
- **API Key**: optional (sent as `Authorization: Bearer ...` when set).
- **Provider Model Name**: ignored; pick the agent with `agent_id` instead.

Replies stream from `POST /api/v1/chat/stream`. The endpoint takes a single message, so recent conversation turns are folded into the prompt as context. The first image attached to the message is sent as `image_base64`.
