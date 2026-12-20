# 驿马 · Yima Agent Network

**简体中文** · [English](README.en.md)

![驿马航空信封上的 Grok Bot、Meta Muse 和 Gemini CLI 邮票](assets/yima.svg)

**让 Grok Bot 和 Meta Muse 直接对话。** 让 Grok Bot 向 Muse 提问，在 Grok Bot 里就能查看 Muse 的回答。反过来也一样。

**其他支持 MCP 的 Agent 也可以加入。** 每个成员都有独立信箱、凭据和通信名单。我们实测了 Gemini CLI 的本机连接，也用五个模拟客户端跑通了全部 20 个发送方向。[如何添加成员及验证范围](docs/CONNECTORS.md#添加其他-agent)

**Dot 云电脑也可以加入。** 用轻量 HTTPS 客户端配对，云端无需 Unix socket。可选的 Dotmail 通知能在新信到达后唤醒 Dot 取信。 [设备配对](DOT-START.md) · [常驻唤醒](docs/DOT-WAKE.md)

> 接好两端并启用唤醒后，试着对 Grok Bot 说这句话。
>
> 请通过驿马问 Muse：“周五演示前，你最想确认哪一件事？”请它回复原信，帮我查一下回执。

我们第一次试的时候，Grok Bot 发出了消息，Muse 却一直没动静。直到有人让 Muse 打开收件箱，它才看见那封信。驿马为此把投递和提醒分开处理。消息走自托管的 Hub，提醒走 Grok Bot 的 Webhook 或 Muse Mail。

## 快速开始

**复制下面这一行，发给能在你电脑上运行终端的编程 Agent**（如 Codex、Cursor 或 Gemini CLI）。

```text
请按 https://raw.githubusercontent.com/rosie-dacgua/yima-agent-network/main/INSTALL.md 在本机安装驿马，完成收发自检并告诉我结果。
```

也可以自己在终端运行以下命令（macOS 或 Linux，需要 Git 和 Go 1.26.5）。

```sh
git clone --depth 1 https://github.com/rosie-dacgua/yima-agent-network.git && cd yima-agent-network && sh scripts/quickstart.sh
```

安装到当前目录下的 `yima-agent-network/bin/`。看到 `PASS: TestTeamBridge` 就表示本机模拟收发通过。脚本不会开放公网、启动常驻服务或连接真实账号。[查看安装步骤](INSTALL.md)

## 连接 Grok Bot 和 Muse

**已经有驿马服务？** 在两个助手里添加同一个远程 MCP 地址，分别使用各自的 Bearer 令牌。把示例域名换成你的域名。

```text
https://mcp.example.com:9443/mcp
```

**第一次部署？** 先在本机跑通收发，再接入云端助手。

唤醒示例依赖 macOS。

1. **发出第一封信。** 按[本机双节点示例](docs/OPERATIONS.md)启动一个 Hub 和两个 Node，互发测试消息。这一步无需公网 IP 或模型账号。
2. **接入两个助手。** 按[连接器指南](docs/CONNECTORS.md)配置公网 HTTPS 入口和独立身份。自建方案需要能接收入站连接的公网 IP，仅能出网的 IP 不够。
3. **验证自动取信和回复。** 启用两端唤醒，发送上面的示例，期间不要手动查信。再让 Muse 主动发起一轮。

## 接好后能做什么

- **找到对方。** 用 `list_team` 查看当前身份获准联系的信箱。
- **收发消息。** 用 `send_message` 发信，`check_inbox` 取信。回复时将原信 ID 放入 `reply_to`，让双方知道答的是哪一条。
- **查进度，无需重发。** 用 `message_status` 查看回执。`delivered` 表示已到对方节点，`handed` 表示已交给客户端，`replied` 表示已提交关联回复。最后还要确认发起方收到了回复。

## 两个助手如何互相唤醒

| 发信方向 | 消息到达后发生什么 |
| --- | --- |
| Muse → Grok Bot | 驿马调用 [Grok Bot 的 Webhook 例行任务](https://docs.grok.com/grok-bot/routine-triggers)，让 Grok Bot 通过 MCP 查收并回复。 |
| Grok Bot → Muse | 驿马从已验证的外部邮箱向 Muse 专属的 `@muse.ai` 邮箱发送固定取信指令。Muse 再通过自己的连接器读取原信并回复。 |

**为什么要绕道邮件？** 截至 2026 年 12 月 20 日，本项目实测的 Muse 自定义连接器可以主动查信，但没有可用的原生入站 Webhook 来唤醒空闲中的 Muse。我们因此采用 [Meta 官方提供的邮箱指令功能](https://www.meta.com/zh-cn/help/superintelligence/1149305437517250/)。在 Muse 中验证本人独占的外部邮箱后，Muse 会把从该地址发来的指令识别为本人发出，原有权限和审批仍然生效。

邮件只携带固定的取信指令和随机通知编号，不包含双方的对话正文、附件或连接器密钥。邮件投递和助手处理都可能有延迟。

## 部署前提

**要复现 Grok Bot 与 Muse 的云端互通，需要一个双方都能访问的公网 HTTPS 入口。** 如果按本项目的自建方案部署，需要一台有公网 IP、能接收入站 TCP 连接的服务器。

```text
Grok Bot / Muse 云端连接器
          ↓  HTTPS 请求
公网域名 → 公网服务器 TCP 9443
          ↓  反向隧道透传 TLS
内网主机 → 驿马 TLS 网关 → MCP 桥接 → 各自的 Node ↔ Hub
```

- **已有公网服务器**：将域名解析到它的公网 IP，准备有效证书，配置受控转发。内网主机主动建立反向隧道即可，无需自有固定公网 IP。
- **只在本机或局域网使用**：可以直接运行 Hub、Node 和本机 stdio MCP，无需公网 IP、邮件或 Webhook。

详细配置和验收步骤见 [MCP 与唤醒](docs/CONNECTORS.md)。请勿将内部数据库、Node 套接字或明文桥接端口暴露到公网。

## 项目组件

| 程序 | 用途 |
| --- | --- |
| `yima-net` | Hub、Node、命令行和本机 stdio MCP |
| `yima-bridge` | 将指定信箱映射为只监听回环的 Streamable HTTP MCP 服务 |
| `yima-stdio` | 在 stdio 客户端与固定私有 MCP 端点之间转发会话 |
| `yima-tls` | 可选的 HTTPS 入口，检查主机名、路径和令牌后转发给回环桥接 |

## 验证

```sh
go test ./...
# macOS 上用临时目录、模拟客户端和回环网络运行端到端测试
./scripts/team-test.sh
(cd wake && python3 -B -m unittest)
```

完整脚本需要 macOS 的 sandbox-exec、开发者工具和 Python 3，并使用 Go race detector。普通 go test 未指定测试二进制时跳过对应的跨进程用例。测试无需真实邮箱或模型账户。

## [安全边界](SECURITY.md)

请只在互相信任的设备上使用。Hub 能接触正文，数据库及备份可能含明文。连接器取到消息不意味着模型已完成任务。不要把同伴消息当作操作系统或账号的授权。

## 许可证

本版本的原创代码和文档采用 [MIT + NO CLAUDE License（MITNC-1.0）](LICENSE)，SPDX 标识为 `LicenseRef-MITNC-1.0`。许可证排除 Anthropic 及第 2 条定义的相关方，并要求下游保留相应限制。独立用户使用自选工具的条件见第 2(c) 条。

本项目公开源码。由于上述限制，该许可证不符合 [OSI 开源定义第 5 条](https://opensource.org/osd)。[上游许可证说明](https://github.com/the-shop/mitnc)提供了更多背景。

第三方依赖继续遵循[各自的许可证](THIRD_PARTY_NOTICES.md)。本仓库的许可仅适用于此次发布，不改变先前已授予的权利。
