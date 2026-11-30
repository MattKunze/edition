# Set up Edition and read your first feed

Install Edition on the computer where you'll read it. You'll need Git, Docker with the Compose plugin, and an internet connection. Docker builds the reader and runs its SQLite database; you don't need Go, Node.js, a database server, or an AI account.

Prefer to hand this to an agent? Give it the [installation runbook](https://raw.githubusercontent.com/obra/edition/main/llms.txt). The [Edition source](https://github.com/obra/edition) includes the Compose file and configuration reference.

## Get a fresh copy

Start Docker, open a terminal, and run:

```sh
docker compose version
git clone https://github.com/obra/edition.git edition-local
cd edition-local
```

Use a new directory and an unused Compose project name (`edition-local` by default here). If you already run Edition, leave its checkout, `.env`, port, and volume alone. Run the remaining commands from the new directory.

## Keep the reader on this computer

The supplied `compose.yaml` publishes on **all network interfaces**. Login is off by default. Before starting Edition, edit `compose.yaml`: under `services.edition.ports`, **replace** the line containing `0.0.0.0` with this one. Keep it as the only port mapping:

```yaml
      - "127.0.0.1:${EDITION_PORT:-8080}:8080"
```

Leave `EDITION_ADDR` alone: it controls the listener inside the container. If another service uses host port 8080, set `EDITION_PORT` to a free port in `.env` and substitute that port in the URLs below.

## Choose whether to use AI

Create a private configuration file only if one doesn't exist:

```sh
(umask 077; test -e .env || cp .env.example .env)
```

For feed reading, leave `LUNAROUTE_API_KEY` empty in `.env` and unset in your shell. Edition fetches feeds and articles from their publishers. Generated briefings and AI topic features need a key: enabling them sends article data to the configured LunaRoute endpoint and may incur charges. If you opt in later, enter the key privately in `.env` and run `docker compose up -d` to apply it. Never share or commit `.env`.

## Start Edition and check the database

```sh
docker compose up -d --build
docker compose port edition 8080
```

Expect `127.0.0.1:8080` (or your chosen port). If it shows another address, run `docker compose stop` and check the mapping before continuing. Open `http://127.0.0.1:8080/api/health` in your browser. Look for both `"status":"ok"` and `"db_ok":true`. Zero feeds, articles, and embeddings are normal on a fresh install.

## Subscribe and open an article

Open `http://127.0.0.1:8080`. In the sidebar (open **Library** on a phone), choose **Manage feeds**, then **Add feed**. Paste an RSS or Atom address, for example `https://go.dev/blog/feed.atom`, into **Feed or site URL**. Choose **Find feeds**, then **Subscribe to The Go Blog** (or your chosen feed).

After **Subscribed!**, close the feed manager. Allow the first poll to finish, then open **All Unread**. Choose **Full article →** or **Read full post →** beneath a post; in compact view, select its headline. If the list stays empty, check `/api/health`: `feed_count` confirms the subscription; `article_count` rises when Edition imports posts.

## Stop and return to your feeds

Run `docker compose stop` to pause Edition and `docker compose start` to resume. The `edition_data` named volume holds `/data/edition.db`, including your subscriptions and reading state. Keep using the same Compose project. Even `docker compose down` followed by `docker compose up -d` keeps this named volume; **do not use `down -v`**, which deletes it.
