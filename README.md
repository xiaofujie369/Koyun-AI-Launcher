# Koyun AI 启动器

配合 [KoyunVPN](https://github.com/xiaofujie369/koyun_vpn) 使用的 AI 程序启动器：在启动 Claude Code、Codex CLI 等程序之前检测网络环境，让它们只能通过节点联网，并在网络出问题时立即结束这些程序。

开源免费，MIT 许可。目前只有 Windows 版（Windows 10 / 11，x64）。

## 怎么用

1. 打开 KoyunVPN，连接一个节点。建议手动选固定节点，不要用"自动选择"。
2. 打开 Koyun AI 启动器，选择程序和项目文件夹，点 **检测并启动**。
3. 所有检测通过后，程序会在一个新窗口中启动。
4. 用完点 **结束会话**，或直接关闭启动器。

Claude Code 首次登录时会显示一个链接。把它粘贴到启动器的输入框，点 **在 AI 浏览器打开**，登录过程也只会走节点。

## 它做了什么

| 时机 | 做的事 |
|---|---|
| 启动前 | 读取 KoyunVPN 的连接信息，**锁定当前节点**（之后 KoyunVPN 自动换节点也不影响本次会话）；通过节点检测出口 IP（claude.ai 与 Cloudflare 两个检测点必须一致）、IP 质量（ip.net.coffee）、目标服务是否可达、本机 IPv6。任何一项失败都不会启动 |
| 启动时 | 程序放进受管进程组（Windows Job Object），代理指向启动器自己的本地转发端口；时区（按出口 IP）和语言只对这个程序生效，不改系统设置 |
| 运行中 | 每 1.5 秒检查 KoyunVPN 内核，每 30 秒检查出口 IP；检测到电脑休眠唤醒时，先暂停联网，重新验证后再放行 |
| 结束时 | 先切断转发端口上的所有连接，再结束整个进程组（包括程序启动的子进程） |

会话会被立即结束的情况：

- KoyunVPN 断开、重连或内核没有响应；
- 出口 IP 改变；
- 休眠唤醒后验证失败；
- 关闭启动器。启动器本身被强制结束时，Windows 也会自动结束进程组。

### 为什么断线时不会用真实 IP 连出去

1. 程序只认启动器的本地代理端口。启动器再用 KoyunVPN 的带密码入口转发，KoyunVPN 每次重连都会换密码，旧会话因此立刻失效：程序连不上，而不是改走直连。
2. 可选的 **防火墙保护**（程序页开启，需要一次管理员授权）：给该程序加一条 Windows 防火墙规则，只允许它连接 127.0.0.1。开启后，即使程序忽略代理设置，或者没有通过启动器打开，也无法直连。

## AI 浏览器

使用本机的 Google Chrome（没有则使用系统自带的 Edge），以独立配置启动：

- 只走锁定的节点；
- 关闭了会绕过代理的 WebRTC UDP 和 QUIC；
- 登录状态与平时的浏览器分开保存。

选择真实的 Chrome / Edge，是因为 Claude、ChatGPT、Cloudflare 对它们兼容性最好，也不需要额外下载内核。打开后默认显示 [ip.net.coffee 的 Claude IP 检测页](https://ip.net.coffee/claude/)。

已知限制：浏览器的时区跟随系统，暂时不能单独修改。

## 支持的程序

- **Claude Code**：推荐[官方原生安装](https://docs.anthropic.com/en/docs/claude-code/setup)：PowerShell 运行 `irm https://claude.ai/install.ps1 | iex`，程序在 `%USERPROFILE%\.local\bin\claude.exe`。**Claude 桌面版（微软商店应用）不能用**，启动器会自动跳过它。npm 安装的版本运行在 `node.exe` 上，不能单独开启防火墙保护。
- **Claude 桌面版**：微软商店版和官网安装版都支持。启动器通过 Chromium 启动参数 `--proxy-server` 让它只走锁定的节点；商店版通过 `%LOCALAPPDATA%\Microsoft\WindowsApps\claude.exe` 启动，并按安装目录管理它的所有进程。启动前必须完全退出 Claude（包括托盘图标），检测页有「关闭并重试」按钮。已知限制：界面时区跟随系统；Claude 桌面版更新后安装目录会变，需要重新开启防火墙保护。
- **Codex CLI**：自动找到 npm 包里的原生 `codex.exe`。
- **自定义程序**：
  - 命令行程序：任何支持 `HTTPS_PROXY` 环境变量的程序；
  - 桌面应用：Electron / Chromium 内核的程序，包括微软商店应用（路径选 `%LOCALAPPDATA%\Microsoft\WindowsApps` 下的同名 .exe）。

  需要填一个检测网址，启动前必须能访问。

## 更新

- 启动器启动 5 秒后检查一次新版本，之后每 6 小时检查一次；也可以在 **设置 → 软件更新** 手动检查。
- 发现新版本时，工作台顶部会提示，点 **立即更新** 即可。
- 下载来源是本仓库的 GitHub Releases。KoyunVPN 已连接时通过节点下载。
- 安装包会先按 `SHA256SUMS` 校验，再替换程序。替换完成后点 **立即重启**，如果有正在运行的会话会被结束。
- 发布方法：推送 `v*` 标签（如 `v0.1.1`），CI 测试通过后自动发布。测试期间都标记为预发布版，启动器也会检查到。

## 反馈与使用数据

- **反馈问题**页可以提交问题描述，可选附带运行日志和检测结果。
- 官方发布版会发送匿名使用数据，用于分析检测失败原因和会话异常，可在 **设置** 里关闭。内容包括：
  - 检测结果（不含程序路径、项目路径和本机 IP）；
  - 会话时长与结束原因；
  - 访问过的服务域名；
  - 版本与系统信息。

  不包括项目内容、账号或对话。设备编号是随机生成的，日志里的电脑用户名和链接参数会被去掉。
- 自己编译的版本不会发送任何数据。后台地址和密钥只在发布时通过 GitHub Secrets（`KOYUN_STATS`、`KOYUN_STATS_KEY`）注入。

## 构建

```bash
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui" -o KoyunAI.exe ./cmd/koyun-ai
```

测试需要 sing-box（用来模拟 KoyunVPN 的本地入口）：

```bash
SINGBOX=/path/to/sing-box KOYUN_NET_TESTS=1 go test -race ./...
```

Windows 上的测试额外覆盖 Job Object 和防火墙规则（需要管理员权限）。

## 说明

- 本项目与 Anthropic、OpenAI 没有任何关系，不提供节点或账号服务。
- 它能减少网络环境问题，但**不能保证账号不被封禁**。请遵守各 AI 服务的使用条款。
- KoyunVPN 的连接信息（`%APPDATA%\Koyun\Koyun\koyun\api.json`）是 KoyunVPN 的内部格式，两边需要一起维护，见 `internal/koyun/koyun.go`。
