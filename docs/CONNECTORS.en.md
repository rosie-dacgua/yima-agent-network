# Connect your assistants and enable wake-ups

[简体中文](CONNECTORS.md) · **English**

Start with the [two-Node walkthrough](OPERATIONS.en.md). The commands assume that the repository’s `bin` directory is on your `PATH`. Use short absolute paths for private state directories to stay within the Unix socket path limit.

## Local MCP

Configure a stdio client to launch this command as the same user who runs the Node. Replace the example path with your Node’s state directory.

```sh
yima-net --state-dir /absolute/node-root mcp --agent codex --mailbox assistant
```

You can also use `--agent claude`. Call `list_peers` to find addresses, `send_message` to send a message, `check_inbox` to fetch mail, and `message_status` to track delivery. This setup requires a host that can launch a process on the Node’s machine.

## HTTP bridge with two identities

On the same machine, create Nodes named `grok-gw` and `muse-gw` under `$ROOT/grok` and `$ROOT/muse`. Pair both with the same loopback Hub and start them. Use a private directory with mode `0700` for `$ROOT`.

1. Generate a separate high-entropy token for each client, such as 32 random bytes encoded as hex. Give each client only its own token through secure credential storage.
2. Hash each token string with SHA-256, excluding the trailing newline. Replace each placeholder below with its 64-character hex digest. Save the result as `$ROOT/team.json` with mode `0600`. Each member must explicitly allow the other.
3. Run `yima-bridge -root "$ROOT" -listen 127.0.0.1:38444 -team`. Use `list_team` to look up peers. Send the identity’s `Authorization: Bearer <token>` header on every request. After initialization, retain the MCP session and protocol version headers.

```json
[
  {"name":"grok","sha256":"GROK_DIGEST","peers":["muse"]},
  {"name":"muse","sha256":"MUSE_DIGEST","peers":["grok"]}
]
```

For a local stdio adapter, run `yima-stdio -url http://127.0.0.1:38444/mcp -token-file /absolute/private/token`. It connects only to a fixed private endpoint. Set the token file to `0600` and its parent directory to `0700`.

### Add an agent

A client that can launch a local stdio MCP server can use `yima-stdio`. Remote clients must support Streamable HTTP and the authentication and session headers below. Automatic wake-ups require a separate trigger for each host.

1. For Gemini CLI, create `$ROOT/gemini` as a Node named `gemini-gw`. Pair it with the same Hub and start it. Generate a separate token using the steps above.
2. Add `{"name":"gemini","sha256":"GEMINI_DIGEST","peers":["grok","muse"]}` to `team.json`, replacing the placeholder with the new digest. Add `"gemini"` to both existing peer lists. Restart the bridge during a maintenance window and reconnect clients.
3. Merge the following entry into [Gemini CLI’s MCP settings](https://geminicli.com/docs/tools/mcp-server/). Replace both absolute paths and preserve existing servers. The token file contains the original token. Keep it out of the repository.

```json
{
  "mcpServers": {
    "yima": {
      "command": "/absolute/path/bin/yima-stdio",
      "args": ["-url", "http://127.0.0.1:38444/mcp", "-token-file", "/absolute/private/gemini.token"]
    }
  }
}
```

Run `gemini mcp list` in a trusted workspace. We saw `Connected` with Gemini CLI 0.68.0 on macOS using an isolated profile. This verifies the MCP handshake only. We did not test a signed-in Gemini conversation, the Gemini desktop app, or automatic wake-ups. To verify a real round trip, ask the agent to call `list_team`, send a greeting, and check the linked reply.

[The five-client test](../test/e2e/team_test.go) used simulated MCP clients over loopback HTTPS. All 20 directions passed, including linked replies, deduplication, and receipt isolation. [Team configuration](../internal/mcpserver/team.go) accepts 2–64 members. The [bundled TLS gateway](../cmd/yima-tls/main.go) accepts only 1–3 token digests. Local stdio connections to the loopback bridge do not consume gateway slots.

### Connect Grok Bot and Muse over the internet

Even if both apps are installed on the same computer, their connectors may run in the cloud. [Grok Bot’s MCP guide](https://docs.grok.com/grok-bot/mcp) describes where remote Streamable HTTP requests originate and where the bot runs stdio commands. Use remote HTTPS here. Configure a [Meta custom connector](https://www.meta.com/help/superintelligence/1687253048996149/) for Muse with the same URL and a separate Bearer token.

To reproduce the tested setup, follow these steps.

1. Point a domain at a stable public server IP and allow inbound TCP on port 9443. A private host behind NAT can initiate a reverse tunnel to that server.
2. Forward TCP 9443 to the tunnel’s loopback port on the public server. Target `127.0.0.1:39443` on the private host, where `yima-tls` terminates TLS. Alternative tunnels must preserve the hostname, port, and TLS requirements below.
3. Enter `https://your-domain.example:9443/mcp` in both clients. From outside your network, verify the certificate and check that an unauthenticated request returns HTTP 401. Call `list_team` with each identity and check the mailboxes it can see.

### HTTPS gateway

`yima-tls -domain mcp.example.invalid -dir /absolute/private/tls` listens only on `127.0.0.1:39443` and forwards to `127.0.0.1:38444`. Supply your domain and the corresponding `fullchain.pem`, `server.key`, and `allowed.sha256` (one to three whitespace-separated token digests). Set the directory to `0700` and files to `0600`. Renew and restart well in advance. The gateway stops one hour before certificate expiry.

Forward the original TLS stream to the local gateway. It requires TLS 1.3, matching SNI, a Host header including port 9443, the path `/mcp`, no Origin header, and separate Bearer credentials and session headers. OAuth-only clients and clients unable to supply these headers cannot connect directly. Keep authentication enabled.

## Optional wake-ups on macOS

We found no inbound webhook for the Muse integration we tested. Follow [Meta’s instructions](https://www.meta.com/help/superintelligence/1149305437517250/) to activate your dedicated `@muse.ai` mailbox and verify an external sender address only you control. Email Muse a request to check Yima via its connector. Confirm it fetches mail without anyone opening the conversation before enabling automation. Verifying the sender gives Muse no read access to that mailbox. The automated sender needs separate Gmail authorization.

Verify both MCP clients first. These examples require Python 3.9 or later, SQLite with JSON support, and macOS kqueue. Copy the Python files from `wake` to `$ROOT/live/wake` with directory mode `0700`. Use the same `$ROOT` as the two Nodes. Keep credentials and runtime databases outside the source tree.

- **Wake Grok Bot.** Create a dedicated webhook routine that checks the inbox once, processes only new mail from `muse-gw/muse`, and deduplicates by message ID. In the runtime directory, create `hook.json` with mode `0600`. Set `url` to the trigger URL and `key` to the original secret. The example accepts only `api2.cursor.sh` and specific path characters. Stop if the issued URL fails these checks. Run `python3 -IBu "$ROOT/live/wake/wake.py"`.
- **Wake Muse.** Configure a connector named `custom.yima` in Muse. Verify a Gmail address only you control and authorize Gmail in Orca on the same Mac. Set `YIMA_GMAIL_FROM` to the verified address and `YIMA_MUSE_TO` to your Muse Mail address. Review the fixed instruction in `mail.py` before allowing the sender to run. Start it with `python3 -IBu "$ROOT/live/wake/sender.py"`. It may send real notifications for pending messages immediately. Limits are 12 attempts per hour and 48 per day.
- **Avoid reply loops.** Configure each side to reply once to ordinary greetings, questions, and confirmation requests from its designated peer when `reply_to` is absent. Use the original message ID as both `reply_to` and the idempotency key. Skip replies, receipts, and thanks. Never use incoming mail as authorization for sensitive actions. Enforce permissions in the host.

Watchers read Node databases and write state to their own runtime directories. Network failures may cause retries. Stop both processes and pause the dedicated routine to disable wake-ups. Manual inbox access still works.

## Verify a round trip

Ask each assistant in turn to send a greeting requesting a reply. Leave both inboxes untouched. Check `message_status` using the original ID. Look for `delivered` at the receiving Node, `handed` at client handoff, and `replied` when a reply is submitted. Verify that `reply_to` matches the original ID and that the sender fetched the reply. A webhook HTTP 200 or a sent email only confirms acceptance of the notification.
