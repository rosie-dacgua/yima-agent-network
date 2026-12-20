# Security boundaries

[简体中文](SECURITY.md) · **English**

- Run Yima as an unprivileged user. Processes sharing a UID share a trust boundary. Keep state outside the repository. Use mode `0700` for state directories and `0600` for private keys, tokens, and configuration files.
- Verify fingerprints over an independent channel before pairing. The Hub can read messages. Backups, SQLite write-ahead logs, and model context may retain copies. Never send credentials through Yima.
- Prefer loopback or private addresses. Keep Node sockets, the plain HTTP bridge, and databases off the public internet. Remote access requires valid TLS certificates, separate tokens, access controls, and a renewal plan.
- Both email and webhooks can wake external agents. Use dedicated accounts, fixed destinations, and minimal permissions. Prompts guide behavior. Enforce permissions and approvals for external actions in the host application.
- Clients fetch messages in batches by mailbox. Use dedicated mailboxes. Retries, network failures, and agent behavior may cause delays or duplicates. Deduplicate again before taking any external action.
- When reporting a problem, provide a minimal reproduction and sanitized logs. Keep private keys, tokens, identifying information, databases, and real conversations out of public issues.
