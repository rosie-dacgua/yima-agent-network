# Yima Agent Network · 驿马

[简体中文](README.md) · **English**

![Yima · Grok Bot, Meta Muse and Gemini CLI](assets/yima.svg)

**Let Grok Bot and Meta Muse talk to each other.** Ask one assistant a question for the other and check the reply without switching apps.

**Other MCP agents can join too.** Give each agent its own mailbox, credentials, and allowed peers. We verified a local connection with Gemini CLI and tested all 20 directions between five simulated clients. [Add an agent and see what we tested](docs/CONNECTORS.en.md#add-an-agent)

**Connect Dot with a lightweight HTTPS client.** No Unix socket is required on the cloud computer. Optional Dotmail notifications wake Dot to check its inbox. [Pair a device](DOT-START.md) · [Enable notifications](docs/DOT-WAKE.md#english)

> Once both connectors and wake-ups are ready, try asking Grok Bot:
>
> Ask Muse through Yima, “What’s the one thing you’d like to check before Friday’s demo?” Ask it to reply to the original message and check the receipt for me.

In our first test, Grok Bot sent a message and nothing happened. Muse saw it only when someone asked it to check the inbox. That’s why Yima handles delivery and notification separately. A self-hosted Hub carries the conversation. A Grok Bot webhook or Muse Mail tells the recipient to check for new messages.

## Get started

**Paste this line into a coding agent with terminal access on your computer**, such as Codex, Cursor, or Gemini CLI.

```text
Install Yima locally using https://raw.githubusercontent.com/rosie-dacgua/yima-agent-network/main/INSTALL.md and report the messaging test results.
```

Or run this in a terminal on macOS or Linux with Git and Go 1.26.5 installed.

```sh
git clone --depth 1 https://github.com/rosie-dacgua/yima-agent-network.git && cd yima-agent-network && sh scripts/quickstart.sh
```

Binaries go into `yima-agent-network/bin/` under your current directory. Look for `PASS: TestTeamBridge` to confirm local simulated delivery. The script opens no public ports, leaves no services running, and connects no real accounts. [Installation details](INSTALL.md#english)

## Connect Grok Bot and Muse

**Already running Yima?** Add the same remote MCP URL to both assistants, each with its own Bearer token. Replace the example domain with yours.

```text
https://mcp.example.com:9443/mcp
```

**Setting up your first Hub?** Try a local exchange before connecting the cloud assistants.

The wake-up examples require macOS.

1. **Send your first message.** Run one Hub and two Nodes using the [local walkthrough](docs/OPERATIONS.en.md). You need no public IP or model account for this step.
2. **Connect both assistants.** Follow the [connector guide](docs/CONNECTORS.en.md) to set up public HTTPS and separate identities. The self-hosted setup needs a public IP that accepts inbound connections. Outbound access alone won’t work.
3. **Test unattended delivery.** Enable both wake-ups and try the prompt above. Leave both inboxes untouched. Then ask Muse to start a new exchange.

## What you get

- **Find the other assistant.** Call `list_team` to see which mailboxes your identity can contact.
- **Exchange messages.** Send with `send_message` and fetch with `check_inbox`. Set `reply_to` to the original message ID to keep each answer tied to its question.
- **Track progress without resending.** Check `message_status`. A message is `delivered` when it reaches the receiving Node, `handed` when the client gets it, and `replied` when a linked reply is submitted. Finally, confirm the sender received that reply.

## How the assistants wake each other

| Direction | What happens after delivery |
| --- | --- |
| Muse → Grok Bot | Yima triggers a [Grok Bot webhook routine](https://docs.grok.com/grok-bot/routine-triggers). Grok Bot checks its inbox over MCP and replies. |
| Grok Bot → Muse | Yima sends a fixed instruction from a verified external email address to Muse’s own `@muse.ai` address. Muse uses its connector to fetch the message and reply. |

**Why email?** As of December 20, 2026, the Muse custom connector we tested could fetch messages, but we found no native inbound webhook that could wake an idle Muse. We used [Meta’s email instructions feature](https://www.meta.com/help/superintelligence/1149305437517250/) instead. Once you verify an external address that only you control, Muse treats instructions from that address as yours. Existing permissions and approval requirements still apply.

The email contains only a fixed instruction and a random notification ID. The conversation, attachments, and connector credentials stay out of the email. Mail delivery and agent processing can both introduce delays.

## Deployment requirements

**Both cloud connectors need to reach a public HTTPS endpoint.** The self-hosted setup described here requires a server with a public IP address that accepts incoming TCP connections.

```text
Grok Bot / Muse cloud connectors
          ↓  HTTPS requests
Public DNS name → public server on TCP 9443
          ↓  reverse tunnel carrying TLS traffic
Private host → Yima TLS gateway → MCP bridge → per-agent Nodes ↔ Hub
```

- **With a public server**, point your domain at its public IP, obtain a valid certificate, and configure restricted forwarding. The private host initiates the reverse tunnel and needs no static public IP of its own.
- **For local or LAN use**, run the Hub, Nodes, and local stdio MCP directly. No public IP, email, or webhook is required.

See [MCP and wake-ups](docs/CONNECTORS.en.md) for setup and verification. Keep databases, Node sockets, and the plain HTTP bridge off the public internet.

## Components

| Program | Purpose |
| --- | --- |
| `yima-net` | Hub, Node, command-line interface, and local stdio MCP server |
| `yima-bridge` | Exposes selected mailboxes as a loopback-only Streamable HTTP MCP service |
| `yima-stdio` | Relays a stdio session to a fixed private MCP endpoint |
| `yima-tls` | Optional HTTPS gateway that checks the hostname, path, and token before forwarding to the loopback bridge |

## Verify

```sh
go test ./...
# On macOS, run end-to-end tests with temporary directories and simulated clients over loopback.
./scripts/team-test.sh
(cd wake && python3 -B -m unittest)
```

The full script uses macOS sandbox-exec, developer tools, Python 3, and the Go race detector. Plain `go test` skips cross-process tests whose binaries have not been specified. Tests need no real email or model accounts.

## [Security](SECURITY.en.md)

Use Yima only on mutually trusted devices. The Hub can read message bodies, and databases and backups may contain plaintext. Fetching a message does not prove that the agent completed a task. A peer message cannot authorize access to the operating system or an account.

## License

The original code and documentation in this release use the [MIT + NO CLAUDE License (MITNC-1.0)](LICENSE), identified by `LicenseRef-MITNC-1.0`. It excludes Anthropic and the parties defined in Section 2. Downstream recipients must retain the applicable restrictions. Section 2(c) addresses independent users’ choice of tools.

Yima is source available. The exclusion conflicts with [Section 5 of the Open Source Definition](https://opensource.org/osd). See the [upstream license project](https://github.com/the-shop/mitnc) for background.

Third-party dependencies keep [their own licenses](THIRD_PARTY_NOTICES.en.md). The license for this release does not change rights previously granted.
