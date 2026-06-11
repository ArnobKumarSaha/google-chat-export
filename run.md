# chat-export — Google Chat message exporter

Exports messages from a Google Chat space after a given timestamp, via the Google Chat REST API.

## One-time setup (already done, repeat only for a new GCP project/account)

1. **Enable Chat API**
   https://console.cloud.google.com/apis/library/chat.googleapis.com → select project → **Enable**

2. **OAuth client (Desktop)**
   https://console.cloud.google.com/auth/clients → **Create client** → type **Desktop app** → download JSON into this dir.
   Current file: `client_secret_176319405093-rcqqgarmvqtgcl7n4al9jsv5r4i38r0q.apps.googleusercontent.com.json`
   - If consent screen setup is forced first: App name `chat-export`, Audience **Internal**.

3. **Configure a Chat app** (required even for read-only user auth, else API returns 404 "Google Chat app not found")
   https://console.cloud.google.com/apis/api/chat.googleapis.com/hangouts-chat → Configuration tab:
   - App name: `chat-export`
   - Avatar URL: `https://developers.google.com/chat/images/quickstart-app-avatar.png`
   - Description: `export tool`
   - Interactive features: off → **Save**

## Auth

### How it works
OAuth2 installed-app flow. The binary:
1. Reads the OAuth client config from `--credentials` (the `client_secret_*.json`).
2. If `~/.config/chat-export/token.json` exists → uses it, no browser. Access token is auto-refreshed via the stored refresh token, so the cache works indefinitely.
3. If not → starts a local callback server on a random `127.0.0.1` port, prints the Google auth URL, and opens it in the browser (`open`).

### First run (interactive)
1. Run any export command. Browser opens (or copy the printed URL).
2. Sign in with **arnob@appscode.com** — must be this account; the space membership and the Internal consent screen are tied to the appscode.com org.
3. Consent screen shows `chat-export` requesting **"View messages and reactions in Google Chat"** (`chat.messages.readonly`) → **Allow**.
4. Browser shows "authorized, you can close this tab" → binary continues automatically.
5. Token saved to `~/.config/chat-export/token.json` (mode 0600).

If the browser doesn't open: copy the `https://accounts.google.com/o/oauth2/auth?...` URL from the terminal. It redirects to `127.0.0.1:<port>` — must be opened on the same machine the binary runs on. Flow times out after 5 min → just rerun.

### Later runs
Non-interactive — token cache is reused silently.

### When auth breaks, in order of likelihood
- **Token revoked/expired** (`invalid_grant` error): `rm ~/.config/chat-export/token.json` → rerun → browser flow again.
- **New scope needed** (e.g. attachments later): scope is baked into the binary; after changing it, delete the token file — cached tokens don't gain scopes.
- **OAuth client deleted in GCP console**: create a new Desktop client (setup step 2), point `--credentials` at the new JSON, delete the token file.
- **403 `access_denied` during consent**: Workspace admin has restricted the app/scope — needs admin allowlisting.

## Build

```bash
cd ~/chat-export
go build -o chat-export .
```

## Run

```bash
CRED="client_secret_176319405093-rcqqgarmvqtgcl7n4al9jsv5r4i38r0q.apps.googleusercontent.com.json"

# export messages after a timestamp (RFC3339, +06:00 = Dhaka)
./chat-export --credentials "$CRED" \
  --space spaces/AAQAeVUIeeE \
  --after 2026-06-11T18:56:00+06:00 \
  --out messages.jsonl

# readable markdown instead of JSONL
./chat-export --credentials "$CRED" --space spaces/AAQAeVUIeeE \
  --after 2026-06-11T18:56:00+06:00 --format md --out messages.md

# list all spaces you are a member of (to find space IDs)
./chat-export --credentials "$CRED" --list-spaces
```

## Finding a space ID

From the chat URL: `...#chat/space/AAQAeVUIeeE` → `spaces/AAQAeVUIeeE`.
Known: `spaces/AAQAeVUIeeE` = **ace-prod-notifications**.

## Notes

- Only spaces you are a member of are readable with user auth.
- `sender.displayName` is empty for webhook/app posts; `sender.name` (`users/<id>`) is always set.
- Output JSONL fields: `name`, `createTime` (UTC), `text`, `sender`, `thread`.
- Pagination is automatic (1000 msgs/page, loops until done).
