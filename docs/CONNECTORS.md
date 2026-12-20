# 接入与唤醒

先完成[本机双节点示例](OPERATIONS.md)。本页命令默认已将仓库的 bin 目录加入 PATH。使用专用的短绝对路径存放运行状态，避免超过 Unix socket 长度限制。

## 本机 MCP

在运行 Node 的同一用户下，将以下程序与参数交给支持 stdio 的客户端。用实际路径替换占位符。

```sh
yima-net --state-dir /absolute/node-root mcp --agent codex --mailbox assistant
```

可用 `--agent claude`。用 `list_peers` 查看地址，`send_message` 发信，`check_inbox` 查收，`message_status` 查状态。只有支持在目标节点本地启动进程的宿主才能直接使用该路径。

## 双身份 HTTP 桥

在同一主机为两端分别建立 Node。下文示例使用 `$ROOT/grok` 和 `$ROOT/muse`，节点名分别为 `grok-gw` 和 `muse-gw`。两者配对到同一回环 Hub 并启动。ROOT 为私有运行目录，权限 0700。

1. 为每位成员独立生成高熵随机令牌，例如 32 字节随机数的十六进制表示。每个令牌只交给对应客户端，通过安全凭据存储提供。
2. 对令牌字符串本身计算 SHA-256，不包含换行。将下面两个占位符分别换成 64 位十六进制摘要，写入 `$ROOT/team.json`，权限 0600。双向许可需要在两端显式列出。
3. 启动 `yima-bridge -root "$ROOT" -listen 127.0.0.1:38444 -team`。团队模式目录工具为 `list_team`。每次请求使用对应身份的 Authorization Bearer 标头，初始化后保留 MCP 会话和协议版本标头。

```json
[
  {"name":"grok","sha256":"GROK_DIGEST","peers":["muse"]},
  {"name":"muse","sha256":"MUSE_DIGEST","peers":["grok"]}
]
```

本机需要 stdio 转接时，使用 `yima-stdio -url http://127.0.0.1:38444/mcp -token-file /absolute/private/token`。它只访问固定私有端点，令牌文件权限 0600，父目录 0700。

### 可选 HTTPS 网关

`yima-tls -domain mcp.example.invalid -dir /absolute/private/tls` 只监听 127.0.0.1:39443，后端为 127.0.0.1:38444。替换为自己的域名，准备对应的 fullchain.pem、server.key 和 allowed.sha256（以空白分隔的 1 至 3 个授权令牌摘要）。目录 0700，文件均为 0600。证书到期前一小时服务会停止，须事先续签并重启。

外部宿主需自行配置受控 TCP 转发，保持原始 TLS 至本机网关。入口严格要求 TLS 1.3、匹配的 SNI、Host 带端口 9443、路径 /mcp、无 Origin、独立 Bearer 和会话头。只支持 OAuth 或不能携带这些标头的客户端无法直接使用。请勿为兼容性关闭认证。

## 可选 macOS 到信唤醒

这部分是特定客户端的集成示例。需要 Python 3.9 或更新版本、SQLite JSON 支持和 macOS kqueue。请先独立验证双方 MCP 工具。将本仓库 wake 下的 Python 文件放在 `$ROOT/live/wake`，目录权限 0700，与 grok、muse 两个节点使用同一个 ROOT。勿在源码仓库内创建凭据或运行数据库。

- **唤醒 Grok Bot**。创建专用 Webhook 例行任务，指示其调用一次收件工具，仅处理 muse-gw/muse 的新信并按消息 ID 去重。在运行目录内创建权限 0600 的 hook.json，字段 url 和 key 分别为触发地址和密钥原值。示例严格限定 api2.cursor.sh 及特定路径字符集。请先核对官方客户端实际发放的地址，不匹配时停止。运行 `python3 -IBu "$ROOT/live/wake/wake.py"`。
- **唤醒 Muse**。在 Muse 内配置名为 custom.yima 的连接器，并验证本人独占的 Gmail 发件地址。在同一台 Mac 上授权 Orca 的 Gmail 功能。设置环境变量 YIMA_GMAIL_FROM 和 YIMA_MUSE_TO，分别为已验证的 Gmail 地址和本人 Muse Mail 地址。检查 mail.py 中的固定指令，确认允许发信后运行 `python3 -IBu "$ROOT/live/wake/sender.py"`。启动时可处理积压的新信并实际发信。邮件通知每小时最多尝试 12 次、每天 48 次。
- **回复规则**。建议只对指定对端无 reply_to 的普通问候、提问和确认请求回复一次，reply_to 和幂等键均使用原信 ID。已有回复、回执和致谢不继续回复。不得根据来信执行敏感操作。两端必须分别配置，提示词不能替代宿主的权限控制。

监听程序只读节点库，在自己的运行目录写入状态。通知受理不保证模型取件，网络异常后可能补发。要停用唤醒，可停止上述两个进程并暂停专用例行任务。手动查信仍可使用。
