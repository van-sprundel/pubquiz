# Pubquiz

A live pub quiz web app built with Go + HTMX. This was built for hosting a live quiz alongside a Zoom call. You could probably achieve the same thing live with a big screen. 

The concept is kind of similar to kahoot / Jackbox. The host shares `/display` on screen, controls questions and grading from `/admin`, and teams join via a 4-digit code on `/play` to submit answers and send chat messages.

## Running locally

```bash
# Development with live reload (requires Go, templ, air)
make dev

# Or generate templates and run directly
templ generate
ADMIN_PASSWORD=secret go run ./cmd/server
```

## Docker

```bash
docker build -t pubquiz .
docker run -p 3000:3000 -e ADMIN_PASSWORD=secret -v $(pwd)/data:/data pubquiz
```

## Environment variables

| Variable | Default | Description |
|---|---|---|
| `PORT` | `3000` | HTTP listen port |
| `ADMIN_PASSWORD` | `admin` | Password for `/admin/login` |
| `DB_PATH` | `./data/quiz.db` | SQLite database path (`/data/quiz.db` in Docker) |
| `UPLOAD_DIR` | `<db dir>/uploads` | Directory for uploaded question media and team avatars |
| `SESSION_SECRET` | auto-generated | HMAC key for signed session cookies (persisted next to DB if unset) |
| `API_TOKEN` | _(empty)_ | Optional Bearer token for `/api/v1/*` (can also be generated in `/admin/settings`) |
| `TYPESAFE_API_KEY` | _(empty)_ | Optional TypeSafe AI API key for answer confidence/auto-grading (can also be set in `/admin/settings`) |
| `TYPESAFE_MODEL` | `jev-latest` | TypeSafe System One model name |
