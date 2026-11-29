# ClipKB — 跨平台个人知识库划词收集与 AI 整理工具 (纯原生 GUI)

ClipKB 是一个采用 **Go + 纯原生操作系统控件** 编写的超轻量个人知识库桌面工具（不依赖浏览器、不打包 Electron/WebView，窗口态内存仅 ~15–25 MB），支持 **Linux (原生 GTK3)** 与 **Windows (原生 Win32 控件)**：

- **双击即开纯原生窗口，零配置文件**：
  - **Linux**：基于系统原生 **GTK3** 控件（原生 Fcitx5/IBus 中文输入、`GtkFileChooserDialog` 目录选择框），直接运行 `./clipkb-linux-amd64` 即可打开主窗口。
  - **Windows**：纯 Go 调用原生 **Win32** 控件（无黑框 GUI、零 CGO），点关闭自动最小化到右下角系统托盘，双击托盘随时唤出。
- **全图形化可视化设置（实时热重载）**：在主窗口切换到 **「⚙️ 可视化设置」** 即可浏览选择 Obsidian 仓库目录、一键套用 Ollama / llama.cpp / DeepSeek 预设、测试 AI 与飞书连通性，保存后实时生效无需重启。
- **鼠标划词即弹出“加入个人知识库”选项**：
  - **Windows**：鼠标拖动选词释放后在光标旁弹出原生 **“＋ 加入知识库”** 悬浮按钮 + 全局快捷键 `Alt+Shift+K`。
  - **Linux (X11 / Wayland)**：自动监听鼠标 PRIMARY 选区，弹出原生桌面操作通知 **“📥 加入个人知识库”**（Fedora 需安装 `xclip xdotool libnotify`）。
- **优先本地 Obsidian + AI 自动整理 + 飞书长连接**：
  - 每条默认作为独立 Markdown 存入 Obsidian `00-Inbox/`，AI 自动生成摘要/标签/双链并归档至对应分类目录及 `_Index.md`；
  - 内置纯 Go **飞书官方长连接 (WebSocket)**，无需公网域名即可在飞书里发消息录入 Inbox、发 `/s 关键词` 返回检索卡片、发 `/organize` 远程触发 AI 整理，并支持多维表格同步。
