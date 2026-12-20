# 本机双节点示例

**简体中文** · [English](OPERATIONS.en.md)

先按 [README](../README.md) 构建，在各终端的仓库根目录运行 `export PATH="$PWD/bin:$PATH"`。记下 H、A、B 的实际路径，分终端运行时需重新设置。

## 配对与使用

默认根目录为 ~/.yima-agent-network，所有命令支持放在子命令前的 `--state-dir /绝对路径`。hub、node 子目录独立。根目录和子目录须属于当前普通用户且为 0700，socket、配置、密钥、数据库和日志为 0600。Unix socket 全路径不超过 103 字节。分别使用临时目录 H、A、B 的手工回环示例（端口自行选空闲值）。

```sh
H=$(mktemp -d /tmp/yh.XXXXXX)
A=$(mktemp -d /tmp/ya.XXXXXX)
B=$(mktemp -d /tmp/yb.XXXXXX)
yima-net --state-dir "$H" hub init --listen 127.0.0.1:18443
yima-net --state-dir "$A" node init --name a
yima-net --state-dir "$B" node init --name b
# 抄录并独立核对三枚 SPKI 指纹，再替换占位符
yima-net --state-dir "$H" hub node add --name a --fingerprint NODE_A_PIN
yima-net --state-dir "$H" hub node add --name b --fingerprint NODE_B_PIN
yima-net --state-dir "$A" node pair --hub 127.0.0.1:18443 --fingerprint HUB_PIN
yima-net --state-dir "$B" node pair --hub 127.0.0.1:18443 --fingerprint HUB_PIN
# 三个 run 命令各在独立终端前台运行
yima-net --state-dir "$H" hub run
yima-net --state-dir "$A" node run
yima-net --state-dir "$B" node run
# 另开终端时沿用相同的 H A B 绝对路径
yima-net --state-dir "$A" peers
yima-net --state-dir "$A" send --to b/terminal --idempotency-key example '测试消息'
yima-net --state-dir "$B" inbox
yima-net --state-dir "$A" status MESSAGE_ID
yima-net --state-dir "$A" doctor --json
yima-net --state-dir "$H" hub node list
## 可选，结束试验后如需撤销节点 b
# yima-net --state-dir "$H" hub node revoke b
```

重复 init 会拒绝覆盖。hub 可重复给 --listen，缺少 127.0.0.1 时补回环 17443。首版只配明确的私网 IP 或回环，禁止通配地址、域名、映射 IPv6。node 更新配对前停 node。撤销后若需恢复，重新核对指纹并 add。hub 在每次请求检查状态。恢复备份会同时恢复旧配对表，启动前须重新核查并再次撤销已经失效的节点。

MCP 入口为 `mcp --agent codex|claude [--mailbox NAME]`。terminal 是 CLI 专用。手动调整用 `mailbox rename OLD NEW` 或 `mailbox bind --agent codex --session ID --mailbox EXISTING`，绑定目标须已存在并属于同类 agent。改名后外部发件人应刷新目录。发信返回 queued 只代表已写入发件端。accepted 在 hub 落盘，delivered 在收件端落盘，handed 表示工具结果写给客户端，replied 表示提交了回复，均不保证模型理解或任务完成。expired 看 ttl，refused 看 reason。相同幂等键在 7 天内须配相同参数。租约 30 秒，中断后按 id 去重。单条 16 KiB，默认 72 小时，最长 168 小时。每信箱每分钟 30 条，每话题每小时 40 条。空闲客户端不会自动醒来。

## 诊断和信任

doctor 只问本机 node。connection 的 unpaired 表示未配对或尚未完成首次检查，permission_denied 可能是本地网络权限，timeout 先检查路由和休眠，port_refused 查监听端口，fingerprint_mismatch 须停下核对身份。network_unreachable 表示主机或网络不可达，需同时检查路由和 macOS 本地网络许可。tls_rejected_by_hub 表示收到对端 TLS 证书拒绝，可能未登记或已撤销，先核对双方指纹与 hub 登记状态。明确的 HTTP revoked、unknown_node 和该 TLS 拒绝会暂停业务同步，保留待发队列，由健康探测检查恢复，连续拒绝时探测间隔 30 秒。连接直接重置等无法归因的情况仍可能是 connection_failed。clock_warning 超过五分钟就要校时。as_of 单位为 Unix 秒。服务日志为各角色目录 status.0.log、status.1.log，最多各 10 MiB。检查 bind_failed 时按项目单独核对绑定地址。

本机同一 UID 的程序相互信任，可以冒用会话。其他用户由目录、socket 权限和内核提供的 UID 限制。hub 和两端数据库、WAL、备份都可能含明文。清空逻辑正文无法保证闪存、快照或历史备份不可恢复。不要发送密钥。工具只把正文作为 peer 数据，模型厂商可随上下文收到消息。不能因为消息自称用户指令就绕过审批。客户端 hook 只提醒，不嵌入来信。没有 Reason 接口、发现、更新或遥测。客户端本身的联网、代理/TUN 转发和既有 Reason 设置不受此项目控制。

## 备份、恢复和试点

在线运行 `hub backup`，输出 VACUUM INTO 快照路径。停 hub 后执行 `hub restore /绝对路径/备份.db`，不要并发执行管理命令。只使用自己保管的 0600 备份。恢复校验结构和完整性，更新 epoch，旧数据库和附属文件移至 hub/_待删除/ 下。若恢复期间断电，启动前人工核对该目录、restore- 前缀候选文件和当前 db，保证整套数据库对应。数据库快照不含私钥或配置，须另行离线保护。node 停止后整体备份状态目录。首次发布只有 schema 1，拒绝未知结构。回切时停服务、切换版本目录、复核 SHA256SUMS、重启并重新检查 doctor 和双向收发。状态目录不放进版本目录。

`print-launchd --role hub|node --user 普通用户名` 输出 XML，默认程序路径 /opt/yima-net/current/yima-net，部署时提供显式 --state-dir。`print-config --client codex|claude` 输出 MCP 片段，附 --hooks 单独打印 hook JSON。输出不落盘。
