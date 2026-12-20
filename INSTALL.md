# 用编程 Agent 安装驿马 · Install Yima with a coding agent

[简体中文](#简体中文) · [English](#english)

## 简体中文

**目标是在用户自己的电脑上下载、构建并验证驿马。** 请用用户的语言报告结果。只在用户授权的工作目录操作。云端沙箱里的安装只在该沙箱有效。

1. 检查系统、当前目录、Git 和 Go。使用 macOS 或 Linux 普通账户、Git 和 Go 1.26.5 或更新的兼容版本。缺少工具时说明缺项，安装系统依赖前征得同意。不要用 sudo。
2. 在可写目录运行以下命令。若目标已存在，选择新的同级目录并同步调整 `cd`。保留已有文件、服务和配置。核对仓库来源、[许可证](LICENSE)和[脚本](scripts/quickstart.sh)后再运行。

```sh
git clone --depth 1 https://github.com/rosie-dacgua/yima-agent-network.git &&
cd yima-agent-network &&
git rev-parse HEAD &&
sh scripts/quickstart.sh
```

3. 确认输出包含 `--- PASS: TestTeamBridge`，运行 `./bin/yima-net version`。报告提交号、安装绝对路径、版本和测试结果。如果失败或跳过，给出失败步骤和脱敏后的原因。不要把编译成功当成收发测试通过。
4. 到此完成本机安装。程序位于仓库的 `bin/`，无需修改 PATH。脚本会下载 Go 依赖，用临时回环服务和模拟客户端验证收发、关联回复、回执、去重及权限隔离，正常结束时清理测试现场。没有常驻服务，也没有接入真实账号。卸载时只需移除本次生成的四个程序，保留用户数据。

用户明确要求继续时，按[本机双节点示例](docs/OPERATIONS.md)或[云端接入指南](docs/CONNECTORS.md)进行。公网入口、真实连接器、发信、Webhook 和自启需另行授权。不要在聊天里索取或输出令牌。

## English

**Download, build, and verify Yima on the user’s computer.** Report results in the user’s language. Work only in an authorized directory. A cloud sandbox installation stays in that sandbox.

1. Check the OS, working directory, Git, and Go. Use an unprivileged macOS or Linux account, Git, and Go 1.26.5 or a compatible newer version. Report missing tools and get approval before installing system dependencies. Do not use sudo.
2. Run the commands below in a writable directory. If the destination exists, use a fresh sibling directory and adjust `cd` accordingly. Preserve existing files, services, and settings. Check the repository origin, [license](LICENSE), and [script](scripts/quickstart.sh) before execution.

```sh
git clone --depth 1 https://github.com/rosie-dacgua/yima-agent-network.git &&
cd yima-agent-network &&
git rev-parse HEAD &&
sh scripts/quickstart.sh
```

3. Require `--- PASS: TestTeamBridge` and run `./bin/yima-net version`. Report the commit, absolute installation path, version, and test result. If the test fails or skips, identify the step and give a sanitized reason. A build alone cannot verify delivery.
4. Stop after local installation. Binaries live in the checkout’s `bin/` directory. No PATH changes are needed. The script downloads Go dependencies and uses temporary loopback services and simulated clients to test delivery, linked replies, receipts, deduplication, and access control. It cleans up test state on normal exit. No persistent service or real account is connected. To uninstall, remove only the four generated binaries and preserve user data.

If requested, continue with the [local walkthrough](docs/OPERATIONS.en.md) or [cloud connector guide](docs/CONNECTORS.en.md). Obtain separate authorization for public exposure, real connectors, mail, webhooks, or automatic startup. Never request or print tokens in chat.
