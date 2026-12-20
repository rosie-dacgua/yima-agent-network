# 接入与唤醒

**简体中文** · [English](CONNECTORS.en.md)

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

### 添加其他 Agent

能启动本地 stdio MCP 进程的客户端可以使用 `yima-stdio`。远程客户端须支持 Streamable HTTP 和下文的认证、会话标头。空闲时自动唤醒还需要宿主提供单独的触发方式。

1. 以 Gemini CLI 为例，在 `$ROOT/gemini` 创建名为 `gemini-gw` 的 Node，配对到同一 Hub 并启动。按上文方法生成独立令牌。
2. 在 `team.json` 数组中追加 `{"name":"gemini","sha256":"GEMINI_DIGEST","peers":["grok","muse"]}`，把占位符替换成新令牌摘要。给原有两个成员的 `peers` 分别加上 `"gemini"`。在维护时段重启桥接并让客户端重新连接。
3. 把以下条目合并到 [Gemini CLI 的 MCP 设置](https://geminicli.com/docs/tools/mcp-server/)，替换两个绝对路径，保留已有服务。令牌文件存放令牌原值，放在仓库之外。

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

在可信工作区运行 `gemini mcp list`。我们在 macOS 隔离环境中用 Gemini CLI 0.68.0 实测得到 `Connected`，验证到 MCP 握手为止。未测试登录后的 Gemini 模型对话、Gemini 桌面版或自动唤醒。要验收真实往返，请让 Agent 调用 `list_team`、发出问候并核对关联回复。

[五端测试](../test/e2e/team_test.go)使用本机回环 HTTPS 和模拟 MCP 客户端，全部 20 个发送方向通过，覆盖关联回复、去重和回执隔离。[团队配置](../internal/mcpserver/team.go)接受 2–64 个成员，[内置 TLS 网关](../cmd/yima-tls/main.go)只接受 1–3 个令牌摘要。本机 stdio 直连回环桥接无需占用公网网关名额。

### Grok Bot 与 Muse 的公网接入

两个助手即使都安装在同一台电脑上，连接器请求也可能从云端发出。[Grok Bot 的 MCP 说明](https://docs.grok.com/grok-bot/mcp)列出了远程 Streamable HTTP 的请求来源，并说明 stdio 命令在 Bot 的云端电脑上运行。这里使用远程 HTTPS。Muse 端通过 [Meta 自定义连接器](https://www.meta.com/help/superintelligence/1687253048996149/) 调用同一个入口，使用独立的 Bearer 凭据。

按已验证的拓扑准备网络：

1. 公网服务器有可从互联网连接的 IP，域名指向该 IP，允许入站 TCP 9443。建议使用稳定的公网地址。内网主机只具备 NAT 出网能力时，可从内网主动建立到这台服务器的反向隧道。
2. 公网服务器将 9443 的 TCP 流量送到反向隧道的回环端口，隧道另一端连到内网主机的 `127.0.0.1:39443`。TLS 在内网的 `yima-tls` 终止。使用其他隧道服务时也须保留域名、端口及下述 TLS 要求。
3. 在两个客户端分别填写 `https://你的域名:9443/mcp`。从外网验证证书并确认未认证请求返回 401，再分别用各自身份调用 `list_team`，核对返回的信箱。仅本机测试成功不足以证明公网可达。

### HTTPS 网关参数

`yima-tls -domain mcp.example.invalid -dir /absolute/private/tls` 只监听 127.0.0.1:39443，后端为 127.0.0.1:38444。替换为自己的域名，准备对应的 fullchain.pem、server.key 和 allowed.sha256（以空白分隔的 1 至 3 个授权令牌摘要）。目录 0700，文件均为 0600。证书到期前一小时服务会停止，须事先续签并重启。

外部宿主需自行配置受控 TCP 转发，保持原始 TLS 至本机网关。入口严格要求 TLS 1.3、匹配的 SNI、Host 带端口 9443、路径 /mcp、无 Origin、独立 Bearer 和会话头。只支持 OAuth 或不能携带这些标头的客户端无法直接使用。请勿为兼容性关闭认证。

## 可选 macOS 到信唤醒

本项目的 Muse 接入未发现可用的入站 Webhook。为使其在空闲时取信，先按 [Meta 官方说明](https://www.meta.com/zh-cn/help/superintelligence/1149305437517250/) 开通 Muse Mail（专属 `@muse.ai` 地址），并在 Muse 设置中验证自己独占的外部发件地址。给 Muse 发一封要求它调用连接器查信的邮件，确认无需手动打开对话就能取件，再启用自动发送。验证发件地址不会授予 Muse 读取该邮箱的权限。自动发信程序需要单独的 Gmail 授权。

这部分是特定客户端的集成示例。需要 Python 3.9 或更新版本、SQLite JSON 支持和 macOS kqueue。请先独立验证双方 MCP 工具。将本仓库 wake 下的 Python 文件放在 `$ROOT/live/wake`，目录权限 0700，与 grok、muse 两个节点使用同一个 ROOT。勿在源码仓库内创建凭据或运行数据库。

- **唤醒 Grok Bot**。创建专用 Webhook 例行任务，指示其调用一次收件工具，仅处理 muse-gw/muse 的新信并按消息 ID 去重。在运行目录内创建权限 0600 的 hook.json，字段 url 和 key 分别为触发地址和密钥原值。示例严格限定 api2.cursor.sh 及特定路径字符集。请先核对官方客户端实际发放的地址，不匹配时停止。运行 `python3 -IBu "$ROOT/live/wake/wake.py"`。
- **唤醒 Muse**。在 Muse 内配置名为 custom.yima 的连接器，并验证本人独占的 Gmail 发件地址。在同一台 Mac 上授权 Orca 的 Gmail 功能。设置环境变量 YIMA_GMAIL_FROM 和 YIMA_MUSE_TO，分别为已验证的 Gmail 地址和本人 Muse Mail 地址。检查 mail.py 中的固定指令，确认允许发信后运行 `python3 -IBu "$ROOT/live/wake/sender.py"`。启动时可处理积压的新信并实际发信。邮件通知每小时最多尝试 12 次、每天 48 次。
- **回复规则**。建议只对指定对端无 reply_to 的普通问候、提问和确认请求回复一次，reply_to 和幂等键均使用原信 ID。已有回复、回执和致谢不继续回复。不得根据来信执行敏感操作。两端必须分别配置，提示词不能替代宿主的权限控制。

监听程序只读节点库，在自己的运行目录写入状态。通知受理不保证模型取件，网络异常后可能补发。要停用唤醒，可停止上述两个进程并暂停专用例行任务。手动查信仍可使用。

## 如何确认唤醒成功

让两端各发送一句普通问候并请求回复，期间不要手动查信。按原信 ID 检查 `message_status`。投递到 Node 时是 `delivered`，客户端取走时是 `handed`，提交关联回复后是 `replied`。最后确认回复的 `reply_to` 指向原信，且发起方也已取走回复。Webhook 的 HTTP 200 或邮件的已发送记录只能证明通知请求被受理。
