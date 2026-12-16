# ai-web ⚡

A self-hosted, ultra-lightweight, high-speed AI chat web app written in **Go**. It has a **dark, quiet** interface (near-black surfaces, one restrained blue accent, no glow effects), a public landing page, zero-buffering streaming (SSE), and a very small server footprint (~15–50 MB RAM).

---

## ✨ Features

- **Single standalone binary**: all static files (HTML, CSS, JS) are embedded into the Go binary. No Node.js, `npm`, `node_modules`, or `pm2` required.
- **Developer mode (live reload, zero rebuild)**:
  - Static files are served straight from disk (`static/`), so CSS, HTML, or JS edits show up immediately **without rebuilding or restarting**.
  - **Automatic live reload via SSE**: saving a file in `static/` reloads the browser automatically.
- **Instant, zero buffering**: Server-Sent Events are sent through an unbuffered HTTP flusher (`X-Accel-Buffering: no` + `flusher.Flush()`), so tokens appear the moment they arrive.
- **Dark, quiet design** (shared tokens in `static/css/brand.css`):
  - Near-black surfaces (`#040509`) with hairline borders; one muted blue accent (`#4f5fe0`) used sparingly. No neon glows or gradient text.
  - Wide, heavy display type (Archivo, expanded) for headlines; Inter for UI text; JetBrains Mono for code, keys and logs.
  - Plain, solid buttons: white for the main action inside the app; pill buttons with an arrow disc on the landing.
  - The "AI core": an original, softly lit canvas animation (`static/js/orb.js`) of a ringed sphere, used on the landing and sign-in pages. It pauses off-screen and shows one still frame for reduced motion.
  - Pages: `welcome.html` (landing, shown at `/` to visitors who are not signed in), `login.html` (split: AI core left, form right; fits one laptop screen), `index.html` (the chat).
  - Clean Markdown rendering with code blocks and one-click copy.
- **Multiple provider formats**:
  - OpenAI-compatible (OpenAI, Groq, DeepSeek, OpenRouter, Ollama, etc.)
  - Google Gemini (`generativelanguage.googleapis.com`)
  - Anthropic (Claude Messages API)
  - Local AI (self-hosted RAG server with `/api/v1/chat/stream`, no API key needed)
- **Smart auto-routing**: detects the required capability (image/audio/document attachments or text keywords) and picks the best-matching model from the database.
- **Central PostgreSQL storage**: tables `models`, `chats`, `messages`, `users`, `sessions`, `api_keys`.
- **Accounts for everyone**:
  - Anyone can create an account with a name, an email address and a password on the sign-in page ("Create one"), and signs in with the email. The email is confirmed with a 6-digit code (sent through email-sender, like Kanban) before the account exists. Turn sign-up off with `ALLOW_REGISTRATION=0`.
  - Sign-ups waiting for their code live only in `user_registrations`; a row moves to `users` when its code is entered. Bots and abandoned sign-ups never reach `users`, are removed a day after their code expires, and `DELETE FROM user_registrations;` is always safe: it never touches a real account.
  - "Forgot password?" emails a 6-digit code to reset the password (all sessions of the account are signed out).
  - The owner signs up like everyone else; the account whose email is `AUTH_EMAIL` is the owner. Set `AUTH_EMAIL` before or after signing up (after: restart once).
  - Each account has its own models, chats and API keys. A new account starts empty and adds its own providers with its own API keys in the Models menu; the owner's models and keys are never used for anyone else.
  - Only the owner (`AUTH_EMAIL`) may point a model at a local or private address (Ollama, a local AI box). Other accounts are limited to public addresses, checked again on every call, so a Base URL cannot reach the server's own network.
  - Sign-in and sign-up are limited to 10 attempts per IP per 10 minutes.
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
| `AUTH_EMAIL`        | The owner's email: the account that signed up with it is the owner | —              |
| `EMAIL_API_URL`     | email-sender endpoint for sign-up and reset codes        | `https://email-sender.andypratamasamudera.com/send-email` |
| `EMAIL_SENDER`, `EMAIL_SENDER_PASSWORD` | The address codes are sent from and its password; without them sign-up and password reset are off | — |
| `OTP_EXPIRY_MINUTES`| How long an emailed code is valid (5–60)                 | `15`                     |
| `ALLOW_REGISTRATION`| `0` closes sign-up; existing accounts can still sign in  | `1` (open)               |
| `SESSION_TTL_HOURS` | Session lifetime in hours                                | `168`                    |
| `COOKIE_SECURE`     | Set to `1` when served over HTTPS                        | `0`                      |

Upgrading from a single-user version: `AUTH_USERNAME`, `AUTH_PASSWORD` and `AUTH_NAME` are no longer used; remove them. Existing models, chats and API keys stay with the old user until the owner signs up with `AUTH_EMAIL`; then they move to the owner's account and the old user is deleted. Its API keys keep working the whole time (Fleet included).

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

### OpenAI-compatible API with tool calling

For agents and tools that speak the OpenAI API (Fleet, aider, opencode, Continue, ...):

```bash
curl -s http://localhost:3000/v1/chat/completions \
  -H "Authorization: Bearer aih_..." \
  -H "Content-Type: application/json" \
  -d '{"model":"auto","messages":[{"role":"user","content":"What is the weather in Jakarta?"}],
       "tools":[{"type":"function","function":{"name":"get_weather","parameters":{"type":"object","properties":{"city":{"type":"string"}}}}}]}'
```

- `GET /v1/models` lists `auto` and every model.
- A request with `tools` only goes to models that have the **Tools** capability ticked in the
  Models menu. Tick it only after **Test Connection** (with Tools ticked) shows a tool call.
- `model: "auto"` routes and falls back: if a model fails or hits its rate limit, the next one
  answers. When every model is rate limited the reply is HTTP 429 with `Retry-After`.
- Nothing is saved to History. `stream: true` is supported (the finished reply is sent as SSE chunks).
- The `X-AiWeb-Model` header names the model that answered.
- Each provider is called through its own OpenAI-compatible endpoint: OpenAI/Groq as configured,
  Google at `.../v1beta/openai/chat/completions`, Anthropic at `/v1/chat/completions`, and Local AI
  at `<server root>/v1/chat/completions` (see below). Gemini's thought signatures
  (`extra_content` on tool calls) are passed through unchanged; send them back as received.

---

## 🏠 Using a Local AI (RAG server)

In the **Models** menu, add a model with API Format **Local AI**:

- **Base URL**: the server root or one of its chat endpoints, e.g. `http://100.97.96.118:8000`. Request options go in the query string:
  `http://100.97.96.118:8000?mode=general&reply_language=en`
  Supported options: `mode` (`hybrid` / `memory` / `general`), `reply_language` (`auto` / `id` / `en`), `agent_id`, `top_k`, `source_id`, `language`.
- **API Key**: optional (sent as `Authorization: Bearer ...` when set).
- **Provider Model Name**: ignored; pick the agent with `agent_id` instead.

**Tool calling**: the knowledge-engine also serves `POST /v1/chat/completions` (OpenAI format,
Ollama behind it, no RAG). To use it, put the engine's `OPENAI_COMPAT_API_KEY` (`lk_...`) in this
model's **API Key** and tick **Tools**. The engine picks its default tool model
(`OPENAI_COMPAT_MODEL`, currently `qwen2.5-coder:7b`); add `tool_model=<ollama model>` to the Base URL
query to choose another.

Replies stream from `POST /api/v1/chat/stream`. The endpoint takes a single message, so recent conversation turns are folded into the prompt as context. The first image attached to the message is sent as `image_base64`.
