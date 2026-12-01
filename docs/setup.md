# Set up Edition and read your first feed

Install Edition on the computer where you'll read it. You'll need Git, Docker with the Compose plugin, and an internet connection. Docker builds the reader and runs its SQLite database; you don't need Go, Node.js, a database server, or an AI account.

Prefer to hand this to an agent? Give it the [installation runbook](../llms.txt). The [Edition source](https://github.com/obra/edition) includes the Compose file and configuration reference.

## Get a fresh copy

Start Docker on this computer and use its local Docker context. Choose a new directory with an unused Compose project name (`edition-local` below). Use a shell without `COMPOSE_*`, `EDITION_*`, or `LUNAROUTE_*` overrides from another project. If you already run Edition, leave its checkout, `.env`, port, and volume alone. In a terminal, run:

```sh
docker compose version &&
  git clone https://github.com/obra/edition.git edition-local &&
  cd edition-local
```

Continue only after the clone succeeds. Run the remaining commands from that new directory.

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

Reading feeds and saving links need no key. Leave `LUNAROUTE_API_KEY` empty in `.env` and unset in your shell. Edition fetches articles from their publishers.

If you want generated briefings and topics for your feeds, enter a LunaRoute key privately in `.env`. With AI enabled, Edition can also send text from manually saved pages to the configured endpoint for embeddings. Charges may apply. If you add a key after installation, run `docker compose up -d` to apply it. Never share or commit `.env`.

## Start Edition and check the database

```sh
docker compose up -d --build
docker compose port edition 8080
```

Expect `127.0.0.1:8080` (or your chosen port). If it shows another address, run `docker compose stop` and check the mapping before continuing. Open `http://127.0.0.1:8080/api/health` in your browser. Look for both `"status":"ok"` and `"db_ok":true`. Zero feeds, articles, and embeddings are normal on a fresh install.

## Subscribe and open an article

Open `http://127.0.0.1:8080`. In the sidebar (open **Library** on a phone), choose **Manage feeds**, then **Add feed**. Paste an RSS or Atom address, for example `https://go.dev/blog/feed.atom`, into **Feed or site URL**. Choose **Find feeds**, then **Subscribe to The Go Blog** (or your chosen feed).

After **Subscribed!**, close the feed manager. Allow the first poll to finish, then open **All Unread** (**Unread** on a phone). Choose **Full article →** or **Read full post →** beneath a post; in compact view, select its headline. If the list stays empty, check `/api/health`: `feed_count` confirms the subscription; `article_count` rises when Edition imports posts.

If you later unsubscribe, Edition stops polling the feed and keeps its articles and bookmarks. Unsaved unread posts are marked read. You can subscribe again using the same feed URL.

## Save a link for later

Open **Saved**, paste a public article URL into **Paste a URL to read later...**, and choose **Save**. Use **+ Note** first if you want to remember why you kept it. New saves appear at the top. The **Unread** filter shows what you still want to read. Unsaving a manually captured page deletes its local copy; unsaving a feed article leaves it in its feed.

## Stop and return to your feeds

Run `docker compose stop` to pause Edition and `docker compose start` to resume. The `edition_data` named volume holds `/data/edition.db`, including your subscriptions and reading state. Keep using the same Compose project. Even `docker compose down` followed by `docker compose up -d` keeps this named volume; **do not use `down -v`**, which deletes it.
