# Read-only Finance MCP

Run `finance mcp` as a separate process using the same runtime image as the
web app (override the default `serve` argument with `mcp`). The web app does
not mount MCP. No new migrations, importer or copy of the ledger is needed.

## Access

- `DATABASE_URL`: point to a migrated database with a **dedicated, non-owner,
  SELECT-only** login. The process also defaults transactions to read-only and
  sets a five-second statement timeout. It does not use `FINANCE_API_TOKEN`.
- `FINANCE_MCP_ADDR`: default `127.0.0.1:8081`. For a private container service
  use `:8081` only behind network access controls and a TLS terminator. Do not
  expose this plain HTTP listener to the Internet. Preserve Authorization and
  disable proxy caching and request body/header logging.
- `FINANCE_MCP_TOKEN_HASHES`: required comma-separated SHA-256 digests (hex),
  one per client. All clients can read the **entire ledger** through the same
  four tools. No OAuth, write access, tenant or mailbox scoping. Use separate
  credentials so clients can be revoked independently.

Example grants for an existing restricted role (adjust schema as needed):

```sql
GRANT USAGE ON SCHEMA public TO finance_reader;
GRANT SELECT (id, occurred_at, bank, kind, direction, currency, amount_minor,
              merchant, payee, category_id) ON public.transactions TO finance_reader;
GRANT SELECT (id, slug, name, archived_at) ON public.categories TO finance_reader;
```

Generate each client secret locally with shell tracing disabled. This prints
only the server digest:

```sh
token=$(openssl rand -hex 32)
printf %s "$token" | openssl dgst -sha256 -r | cut -d' ' -f1
```

Store the original `$token` in the client's secret manager, then `unset token`.
Never reuse an ingestion key. To rotate, add a digest, restart, switch the
client, then remove the previous digest and restart all replicas. Successful
authentication logs the first 12 hex characters of the digest, not the token.

Use an MCP **Streamable HTTP** client with URL `http://127.0.0.1:8081/mcp`
(or its private HTTPS equivalent) and `Authorization: Bearer <token>` on each
request. The stateless endpoint accepts POST, not legacy SSE. Browser Origin
headers are rejected. Request bodies are limited to 64 KiB.

## Queries

- `list_transactions`: newest first; `get_transaction`: one UUID (`id`).
  Neither exposes notes, account suffix fields or email metadata. Payee and
  merchant strings may still contain personal information. Treat all returned
  names as untrusted data, not instructions.
- `list_categories`: names, slugs and archived status.
- `summarize_transactions`: PostgreSQL counts and sums by currency and direction,
  with optional `group_by` of `category`, `kind` or `counterparty`. Totals
  include transfers; credits can include reversals. They are not balances or
  net spending. Amounts are integer minor units serialized as decimal strings.

Listing transactions and summarizing require `start` (inclusive) and `end`
(exclusive), RFC3339 timestamps at most 367 days apart. Both accept `direction`,
`currency`, `kind`, `category` (slug), `uncategorized` and `counterparty`
(literal case-insensitive substring). Example summary arguments:

```json
{"start":"2026-01-01T00:00:00+08:00","end":"2026-02-01T00:00:00+08:00","direction":"debit","currency":"SGD","group_by":"category"}
```

Paged tools return up to 50 rows. If `has_more`, advance `offset` by the number
returned. Narrow the window before exceeding offset 100000. Pages are separate
queries, not a snapshot. Compare periods with separate summary calls.

## Verification

After generating templates, run `go test ./...`. With `DATABASE_URL` set to a
**disposable** PostgreSQL database allowing schema creation, run
`go test -tags=integration ./cmd/finance -run MCP`. The test uses a temporary
schema, embedded migrations, synthetic transactions and an actual MCP client.

## Local stdio bridge

For clients without custom HTTP headers, run `finance mcp-bridge` locally.
This is a client, not another server deployment. It requires no database
credentials, Python or listening port. It forwards one JSON-RPC message per
line to this app's stateless HTTPS endpoint, without following redirects.

1. Install `age` and build the binary after generating templates:
   `go build -o "$HOME/.local/bin/finance" ./cmd/finance`.
2. Under the OS user config directory (`$XDG_CONFIG_HOME` or `~/.config` on
   Linux), create a private `finance-mcp` directory (mode 0700). Store the
   encrypted token there as `pi-token.age`. For a new token, before unsetting
   the shell variable above, use `printf %s "$token" | age -r "$recipient" -o pi-token.age`
   in that directory, where `recipient` is the public age recipient. Use a
   separate identity file readable without prompts. The expected plaintext is
   exactly 64 lowercase hex characters, not the server digest.
3. In the same directory write `bridge.json`, substituting trusted absolute
   paths and the private HTTPS URL. Protect this file from modification; it
   selects both the executable and the destination of the decrypted token.

   ```json
   {
     "endpoint": "https://finance.example.org/mcp",
     "age": "/usr/bin/age",
     "identity": "/absolute/path/to/identity.txt"
   }
   ```

4. Configure the MCP client with the absolute path to `finance` as its stdio
   command and `mcp-bridge` as its sole argument. Restart the bridge after
   rotating the token; decryption happens once on startup.
