# ClipKB — 跨平台个人知识库划词收集与 AI 整理工具 (Go)

ClipKB 是一个采用 **纯 Go（零第三方依赖、`CGO_ENABLED=0`）** 编写的跨平台个人知识库工具，支持 **Windows** 与 **Linux (X11 / Wayland)**：

1. **鼠标划词即弹出“加入个人知识库”选项 + Windows 原生系统托盘**：
   - **Windows**：纯 Win32 原生悬浮按钮（鼠标拖动选词后在光标旁弹出 **“＋ 加入知识库”**，不抢焦点，点击即入库），同时支持全局快捷键 `Alt+Shift+K` 以及 **系统托盘图标与右键菜单**（双击打开本地检索面板，右键可一键抓取剪贴板、触发 AI 整理、同步飞书或退出）。
   - **Linux (KDE Plasma / GNOME / X11 / Wayland)**：自动监听鼠标 PRIMARY 选区（无需按 `Ctrl+C`），弹出原生桌面操作通知按钮 **“📥 加入个人知识库”**；也可将 `clipkb capture` 绑定到任意系统快捷键（如 `Meta+Shift+K`）。
   - **浏览器增强**：内置 Web 控制台提供一键拖拽的 **书签栏划词脚本 (Bookmarklet)**，网页选中文字直接附带标题与 URL 入库。
2. **默认原子化存入本地 Obsidian `00-Inbox/`**：
   - 每一条收集的内容都作为独立的 Markdown 消息文件存入 `00-Inbox/YYYYMMDD-HHMMSS-xxxxxx.md`，自带标准 Obsidian YAML Frontmatter（`id`、`created`、`source`、`status: inbox`、`tags`）。
3. **AI 自动整理与分类归档**：
   - 兼容所有 **OpenAI Chat Completions 接口**（本地 Ollama、llama.cpp、vLLM，或 DeepSeek、通义千问、OpenAI 等云端 API）。
   - 自动提炼标题、摘要、标签、Obsidian 双向链接 `[[相关主题]]`，将笔记从 `00-Inbox/` 归档到对应分类目录，并自动维护每个分类的 `_Index.md` (MOC)。
4. **随时随地全文检索 + 飞书长连接免公网接入**：
   - **本地检索**：内置 Web 检索面板（`http://127.0.0.1:18765`）+ 终端命令 `clipkb search <关键词>`。
   - **飞书自建应用机器人 — 官方长连接模式（默认开启，无需公网 IP/域名）**：
     - 直接从本机主动建立到飞书开放平台的 WebSocket 长连接（内置纯 Go Protobuf 帧编解码、自动心跳与断线重连）。
     - 在飞书里发 `/s 关键词`（或 `? 关键词`、`搜 关键词`）直接返回 **飞书交互式卡片**；发任意文字直接录入本地 Obsidian Inbox；发 `/organize` 远程触发 AI 整理。
   - **飞书多维表格 (Bitable) 同步** 与 **自定义群机器人 Webhook 推送** 同样完整支持。

---

## 快速开始

### 1. 直接使用预编译二进制（已内置在 `bin/` 目录）

- **Linux (`x86_64`)**: `bin/clipkb-linux-amd64`
- **Windows (`x86_64`)**: `bin/clipkb-windows-amd64.exe`

也可自行从源码编译：

```bash
# 运行全部单元测试
go test ./...

# 编译 Linux 版
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags="-s -w" -o bin/clipkb-linux-amd64 ./cmd/clipkb

# 编译 Windows 版（隐藏控制台黑窗可附加 -H=windowsgui）
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags="-s -w" -o bin/clipkb-windows-amd64.exe ./cmd/clipkb
```

### 2. 初始化配置

```bash
./bin/clipkb-linux-amd64 init
# Windows:
# .\bin\clipkb-windows-amd64.exe init
```

默认配置会生成在 `~/.config/clipkb/config.json`（Windows 为 `%USERPROFILE%\.config\clipkb\config.json`）。编辑 `obsidian.vault_path` 指向你的 Obsidian 知识库目录即可。

### 3. 启动常驻服务

```bash
./bin/clipkb-linux-amd64 run
```

启动后打开浏览器访问 **`http://127.0.0.1:18765`** 即可使用本地检索、快捷录入、一键 AI 整理与飞书同步面板。Windows 下会在右下角系统托盘自动出现图标，双击即可打开检索面板，右键可随时操作或退出。

---

## Linux 环境依赖与自启动（Fedora / KDE Plasma 6 示例）

1. **安装划词读取与弹窗依赖**（X11 装 `xclip` + `xdotool` + `libnotify`，Wayland 装 `wl-clipboard` + `libnotify`）：
   ```bash
   sudo dnf install -y xclip xdotool libnotify
   ```
2. **安装 systemd 用户级自启服务**：
   ```bash
   cp bin/clipkb-linux-amd64 ~/.local/bin/clipkb
   chmod +x ~/.local/bin/clipkb
   mkdir -p ~/.config/systemd/user
   cp deploy/clipkb.service ~/.config/systemd/user/
   systemctl --user daemon-reload
   systemctl --user enable --now clipkb.service
   ```

---

## 接入飞书指南

### 方式 A：飞书长连接模式（推荐，无需公网 IP / 域名 / 内网穿透）

1. 在 [飞书开放平台](https://open.feishu.cn/app) 创建企业自建应用，开启 **机器人** 能力。
2. 开通权限：`im:message`、`im:message:send_as_bot`、`im:message.p2p_msg:readonly`（如需同步多维表格，再加 `bitable:app`）。
3. 将 `app_id`、`app_secret` 填入 `config.json` 的 `feishu` 段，保持 `"long_connection": true`（国际版 Lark 可将 `domain` 改为 `"https://open.larksuite.com"`），先在本机启动 `clipkb run`。
4. 在飞书开放平台「事件与回调 → 订阅方式」选择 **使用长连接接收事件** 并保存，然后添加事件 `im.message.receive_v1`（接收消息），发布应用版本即可。
5. 在飞书里给机器人发消息：
   - 直接发一段文字 → 自动存入 Obsidian `00-Inbox/`
   - 发 `/s Tailscale` 或 `搜 Tailscale` → 返回知识库检索卡片
   - 发 `/organize` → 远程触发 AI 整理 Inbox

### 方式 B：飞书多维表格同步

在多维表格中创建以下文本列：`标题`、`内容`、`摘要`、`分类`、`标签`、`状态`、`来源`、`本地ID`、`创建时间`。将 URL 中的 `app_token` 和 `table_id` 填入 `config.json` 的 `bitable_app_token` 与 `bitable_table_id`，开启 `auto_sync: true` 或通过托盘/Web 控制台点击「同步到飞书」即可。

### 方式 C：飞书自定义群机器人（30 秒零门槛单向推送）

在自己的飞书群聊中添加「自定义机器人」，复制 Webhook 地址（及可选签名密钥）填入 `config.json` 的 `webhook_url` / `webhook_secret`，将 `auto_sync` 设为 `true`。
