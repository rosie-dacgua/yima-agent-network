# 驿马设备配对预览版 · Dot device pairing preview

请先阅读脚本和 [LICENSE](LICENSE)。以下自检不联系正式服务器。需要长期运行时参阅[团队模式和通知配置](docs/DOT-WAKE.md)。不要显示或上传私钥。

## Dot 云电脑自检

使用 Linux 或 macOS 普通账户、Go 1.26.5 和可执行的临时目录。在解压目录运行以下命令。首次构建会下载 Go 依赖。

```sh
go mod download && go mod verify
sh scripts/device-cloud-test.sh
```

确认 `TestDeviceCloud`、`TestDeviceGrant`、`TestDeviceEndpoint` 均显示 PASS，且没有 SKIP。报告操作系统、Go 版本、各测试结果及脱敏的失败原因。这个测试只监听回环 HTTPS，使用临时证书和模拟目录，验证设备申请、拒绝、批准、查询和撤销。它不测试正式账号或后台唤醒。不要运行普通 quickstart，后者仍需 Unix socket。

## 完整隔离验证

在允许 Unix socket 的服务端开发机运行 `sh scripts/device-test.sh`。它额外启动临时 Hub、三个 Node、独立 TLS 设备网关和本机测试客户端，使用不同短进程执行收发，验证两个方向的原信、关联回复、回执、去重和第三方拒绝。无需正式凭据。源码中 `cmd/yima-client` 的命令结构参考 Dot 提交的实验客户端，配对和请求认证采用新实现。没有合入实验包中两种服务端原型。

## 独立试点设置

先在独立环境按 [双节点指南](docs/OPERATIONS.md) 建立两个专用节点，在同一私有根目录 `$ROOT/dot` 和 `$ROOT/test` 下分别命名 `dot-gw`、`test-gw`，配对到相同的隔离 Hub 并启动。不要使用真实成员的信箱。服务端用 `yima-net --state-dir "$ROOT/test" mcp --agent codex --mailbox test` 提供测试对端。使用 `go build -buildvcs=false -trimpath -o ./bin/ ./cmd/...` 构建。以下地址仅为示例。

```sh
export URL=https://device.example.invalid/device/mcp
export GRANTS="$ROOT/grants"
mkdir -m 700 "$GRANTS"
./bin/yima-device -dir "$GRANTS" -root "$ROOT" -url "$URL" -listen 127.0.0.1:39445 -cert "$ROOT/fullchain.pem" -key "$ROOT/server.key" serve
```

网关只绑定 IPv4 回环。TLS 私钥 0600。部署到远端需经授权配置 TLS 透传至该监听，保留 Host。独立主机名可用 SNI 分流。原有 `/mcp` 不会自动识别新路径，单纯将域名换成在用域名无法接通。不要用公开代理把未认证请求直接转到内部桥接。

设备上只需构建客户端。将 URL 设置为管理员核实的实际地址，操作期间保留同一私有目录。

```sh
go build -buildvcs=false -trimpath -o ./yima-client ./cmd/yima-client
DEVICE=$(mktemp -d)
./yima-client -dir "$DEVICE" -url "$URL" join
```

join 在本机生成 Ed25519 私钥并以 0600 存储，只输出公开申请码。它不访问网络。通过已核实的独立渠道将完整申请码交给管理员，防止他人替换申请码。只审批本人刚发起的请求。管理员在 5 分钟内核对设备和地址，在服务器另一个终端使用相同 URL 和 GRANTS 运行以下命令。

```sh
./bin/yima-device -dir "$GRANTS" -url "$URL" approve "$CODE"
```

授权 15 分钟，单设备独占，不能自动续期。先执行 peers 确认身份和唯一允许的对端，再按授权范围测试。正文从标准输入读取，重试同一请求时复用幂等键。

```sh
client() { ./yima-client -dir "$DEVICE" -url "$URL" "$@"; }
client peers
printf '%s' 'hello' | client send test-gw/test unique-key-1
client status "$ID"
client inbox
printf '%s' 'received' | client reply "$INCOMING_ID" "$INCOMING_ID"
```

撤销由服务器管理员执行 `./bin/yima-device -dir "$GRANTS" revoke`。到期后再次配对前也要清除 active。新配对使用新的客户端目录。保留 used-* 防止旧申请复用。同一信箱含历史记录，只能重新授予同一可信主体。回滚时撤销、停止独立进程，撤掉仅为该服务设置的转发，保留原服务。

## 安全与限制

这是实验性本机审批协议，不是 OAuth 设备授权标准实现。服务端不发放长期 Bearer 凭据。每次 MCP 请求先获取 30 秒一次性随机值，客户端签署端点、随机值、方法、相关标头和正文摘要。网关核验签名与授权后交给进程内的受限桥接。重启后旧随机值失效。撤销阻止后续请求，已受理的请求可能完成。仅支持 HTTPS TLS 1.3，可沿用系统代理，拒绝重定向。私钥在客户端的安全性取决于宿主及同 UID 进程。TLS 检查代理仍能看到消息和修改响应，勿处理敏感内容。设备客户端本身不常驻。可选通知服务另行安装。未提供端到端加密或生产级抗滥用保障。

## English quick check

Use Go 1.26.5 from the extracted source tree. Run `go mod download && go mod verify` and `sh scripts/device-cloud-test.sh`. This loopback HTTPS test uses a simulated MCP directory, requires no Unix socket, and does not contact a deployed Yima server. The separate `scripts/device-test.sh` adds real local Hub and Node processes on a compatible development host. Device enrollment uses an operator-approved public request valid for five minutes. A grant lasts 15 minutes and permits only `dot-gw/dot` to contact `test-gw/test`. Keep the private key on the device. A TLS inspection proxy can still read messages and alter responses. Automatic wake-ups require the separate [notification service](docs/DOT-WAKE.md#english).

## 可选团队模式 / Optional team mode

上述 15 分钟限制适用于默认试点。仅在管理员明确批准后，使用独立的私有授权目录，在服务端的 `serve` 与 `approve` 子命令前都加 `-team90`。这会签发固定 90 天、可提前撤销的授权。正式节点 dot、grok、muse、duet 必须在同一根目录下并配对至相同 Hub。在原团队成员表中把 dot 声明为外部节点（sha256 为 node），仅允许与 grok、muse、duet 三方互通，逐一添加反向许可。请在切换前备份成员表并验证隔离。使用同一授权目录执行 `yima-device -dir "$GRANTS" revoke`。云环境重建后应撤销旧授权并重新配对。客户端单次 HTTP 超时 45 秒，仅在获取挑战超时时自动重试一次。写操作结果不明时核对回执并复用原幂等键。

The 15-minute limit above applies to the default pilot. With explicit operator approval, use a separate private grant directory and pass `-team90` before both `serve` and `approve` for a revocable 90-day grant. The dot, grok, muse and duet nodes must share a root and Hub. Register dot as an external node with reciprocal access only to grok, muse and duet. Back up the registry and verify isolation before switching. Revoke the old device before pairing a replacement. The HTTP timeout is 45 seconds. Only a timed-out challenge is retried once. Check receipts before retrying a write with the original idempotency key.
