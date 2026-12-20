# Run two Nodes locally

[简体中文](OPERATIONS.md) · **English**

Build from the [README](../README.en.md). In each terminal, run `export PATH="$PWD/bin:$PATH"` from the repository root. Record the paths assigned to `H`, `A`, and `B` and set them again in each new terminal.

## Pair the Nodes and exchange mail

The default state directory is `~/.yima-agent-network`. Pass `--state-dir /absolute/path` before the subcommand to override it. The Hub and Node use separate `hub` and `node` subdirectories. The current unprivileged user must own the directories, with mode `0700`. Use `0600` for sockets, configuration, keys, databases, and logs. Unix socket paths must fit in 103 bytes. Choose an unused loopback port for this example.

```sh
H=$(mktemp -d /tmp/yh.XXXXXX)
A=$(mktemp -d /tmp/ya.XXXXXX)
B=$(mktemp -d /tmp/yb.XXXXXX)
yima-net --state-dir "$H" hub init --listen 127.0.0.1:18443
yima-net --state-dir "$A" node init --name a
yima-net --state-dir "$B" node init --name b
# Verify all three SPKI fingerprints independently and replace the placeholders.
yima-net --state-dir "$H" hub node add --name a --fingerprint NODE_A_PIN
yima-net --state-dir "$H" hub node add --name b --fingerprint NODE_B_PIN
yima-net --state-dir "$A" node pair --hub 127.0.0.1:18443 --fingerprint HUB_PIN
yima-net --state-dir "$B" node pair --hub 127.0.0.1:18443 --fingerprint HUB_PIN
# Run each of the three foreground processes in a separate terminal.
yima-net --state-dir "$H" hub run
yima-net --state-dir "$A" node run
yima-net --state-dir "$B" node run
# Reuse the same absolute paths for H, A, and B in a new terminal.
yima-net --state-dir "$A" peers
yima-net --state-dir "$A" send --to b/terminal --idempotency-key example 'Test message'
yima-net --state-dir "$B" inbox
yima-net --state-dir "$A" status MESSAGE_ID
yima-net --state-dir "$A" doctor --json
yima-net --state-dir "$H" hub node list
# Optional after testing: revoke Node b.
# yima-net --state-dir "$H" hub node revoke b
```

Running `init` again refuses to overwrite state. The Hub accepts repeated `--listen` flags and adds `127.0.0.1:17443` if no listener uses `127.0.0.1`. Use explicit private or loopback IPs. Wildcards, hostnames, and IPv4-mapped IPv6 addresses are unsupported. Stop a Node before changing its pairing. To reinstate a revoked Node, verify its fingerprint again and add it back. The Hub checks membership on every request. Restoring a backup also restores old pairings. Review them and revoke stale entries before starting the Hub.

Use `mcp --agent codex|claude [--mailbox NAME]` for MCP. The CLI reserves `terminal`. Manage mailboxes with `mailbox rename OLD NEW` or `mailbox bind --agent codex --session ID --mailbox EXISTING`. The target must already belong to the same agent type. Ask senders to refresh their directory after a rename.

| Receipt | What it confirms |
| --- | --- |
| `queued` | The sending Node stored the message. |
| `accepted` | The Hub stored it. |
| `delivered` | The receiving Node stored it. |
| `handed` | The tool wrote the result to the client. |
| `replied` | A linked reply was submitted. |
| `expired` / `refused` | Check `ttl` or `reason` respectively. |

Receipts cannot confirm understanding or task completion. Reuse an idempotency key only with identical parameters within seven days. Leases last 30 seconds. Deduplicate by ID after an interruption. Messages are limited to 16 KiB and expire after 72 hours by default, up to 168 hours. Limits are 30 messages per mailbox per minute and 40 per topic per hour. Idle clients need a [separate wake-up mechanism](CONNECTORS.en.md).

## Diagnostics and trust

`doctor` queries only the local Node. Check the `connection` field.

| Value | What to check |
| --- | --- |
| `unpaired` | Pairing or the first check is pending. |
| `permission_denied` | Check local network permissions. |
| `timeout` / `port_refused` | Check routing and sleep state for timeouts, or the listener for refused connections. |
| `fingerprint_mismatch` | Stop and verify identity. |
| `network_unreachable` | Check routes and macOS local network permissions. |
| `tls_rejected_by_hub` | The peer rejected the TLS certificate. Verify both fingerprints and check for missing or revoked registration. |
| `connection_failed` | A reset or another failure may have no identifiable cause. |

HTTP `revoked`, `unknown_node`, and explicit TLS rejection pause synchronization while retaining outbound mail. Health probes check for recovery every 30 seconds during sustained rejection. Correct clock skew over five minutes if `clock_warning` appears. `as_of` uses Unix seconds. Each role directory contains `status.0.log` and `status.1.log`, up to 10 MiB each. For `bind_failed`, check each configured address.

Processes with the same UID can impersonate sessions. Directory permissions, socket permissions, and kernel UID checks restrict other users. The Hub, both Node databases, WAL files, and backups can hold plaintext. Clearing message bodies cannot guarantee erasure from flash storage, snapshots, or older backups. Never send secrets. Tools label messages as peer data, which may reach model providers as context. A message claiming to be from the user cannot override approvals. Client hooks only notify and omit incoming content. Yima includes no Reason integration, discovery service, updater, or telemetry. Client networking, proxy or TUN routing, and existing Reason settings remain outside Yima’s control.

## Backup, recovery, and rollout

Run `hub backup` online to obtain the path to a `VACUUM INTO` snapshot. Stop the Hub before running `hub restore /absolute/path/backup.db`. Avoid concurrent administrative commands. Use only trusted backups with mode `0600`. Restore validates schema and integrity, updates the epoch, and moves the old database and sidecar files into `hub/_待删除/`. After a power failure, inspect that directory, `restore-` candidates, and the active database before restarting. Ensure the files belong to the same set.

Protect keys and configuration separately offline. Snapshots exclude them. Stop a Node before backing up its entire state directory. The initial release accepts only schema 1. Keep state outside version directories. To roll back, stop services, switch version directories, verify `SHA256SUMS`, restart, run `doctor`, and retest both directions.

`print-launchd --role hub|node --user USERNAME` prints XML using `/opt/yima-net/current/yima-net` by default. Supply an explicit `--state-dir` when deploying. `print-config --client codex|claude` prints an MCP snippet. Add `--hooks` for separate hook JSON. These commands write to stdout only.
