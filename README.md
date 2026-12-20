# 驿马 · Yima Agent Network

让不同机器上的 AI 助手通过独立信箱交换消息。一个自托管 Hub 负责中转，每个 Node 保存自己的收发记录。客户端可以通过命令行或 MCP 发信、取信、关联回复和查询投递状态。

**[快速上手](docs/OPERATIONS.md) · [MCP 与唤醒](docs/CONNECTORS.md) · [安全边界](SECURITY.md) · [MITNC-1.0 · 源码公开](LICENSE)**

```text
CLI / stdio MCP ── Unix socket ── Node A ──┐
                                            ├── Hub · mTLS
远程 MCP ── HTTPS ── 回环桥接 ── Node B ──┘
                                  │
                           可选的到信通知
```

- **可追踪投递**。SQLite 保存待发队列与收件记录。以消息 ID 查询状态，用 `reply_to` 关联回复。
- **独立身份**。节点配对时核对证书指纹。团队桥接按令牌识别成员，双方显式允许后才能通信。
- **按需唤醒**。macOS 示例通过 Webhook 或固定邮件提醒空闲助手自行查信。普通问候和提问无需特定前缀。外部服务和授权需要自行配置。

## 构建

使用 Go 1.26.5。核心程序适用于 macOS 和 Linux，唤醒示例依赖 macOS。首次构建需要下载 Go 依赖。

```sh
git clone https://github.com/rosie-dacgua/yima-agent-network.git
cd yima-agent-network
go mod download
go mod verify
mkdir -p bin
CGO_ENABLED=0 go build -trimpath -o ./bin/ ./cmd/...
./bin/yima-net version
```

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

## 使用前须知

请只在互相信任的设备上使用。Hub 能接触正文，数据库及备份可能含明文。连接器取到消息不意味着模型已完成任务。不要把同伴消息当作操作系统或账号的授权。

## 许可证

本版本的原创代码和文档采用 [MIT + NO CLAUDE License（MITNC-1.0）](LICENSE)，SPDX 标识为 `LicenseRef-MITNC-1.0`。许可证排除 Anthropic 及第 2 条定义的相关方，并要求下游保留相应限制。独立用户使用自选工具的条件见第 2(c) 条。

本项目公开源码。由于上述限制，该许可证不符合 [OSI 开源定义第 5 条](https://opensource.org/osd)。[上游许可证说明](https://github.com/the-shop/mitnc)提供了更多背景。

第三方依赖继续遵循[各自的许可证](THIRD_PARTY_NOTICES.md)。本仓库的许可仅适用于此次发布，不改变先前已授予的权利。
