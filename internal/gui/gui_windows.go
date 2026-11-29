//go:build windows

package gui

import (
	"context"
	"fmt"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"clipkb/internal/assets"
	"clipkb/internal/config"
	"clipkb/internal/server"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procUpdateWindow        = user32.NewProc("UpdateWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procSendMessageW        = user32.NewProc("SendMessageW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procSetWindowTextW      = user32.NewProc("SetWindowTextW")
	procGetWindowTextLength = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW      = user32.NewProc("GetWindowTextW")
	procMessageBoxW         = user32.NewProc("MessageBoxW")
	procLoadImageW          = user32.NewProc("LoadImageW")
	procSetProcessDpiAware  = user32.NewProc("SetProcessDPIAware")
	procSetProcessDpiCtx    = user32.NewProc("SetProcessDpiAwarenessContext")
	procGetDpiForWindow     = user32.NewProc("GetDpiForWindow")
	procGetDpiForSystem     = user32.NewProc("GetDpiForSystem")
	procCreateFontW         = gdi32.NewProc("CreateFontW")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
)

const (
	wsOverlappedWindow = 0x00CF0000
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsBorder           = 0x00800000
	wsTabStop          = 0x00010000
	wsVScroll          = 0x00200000
	wsExClientEdge     = 0x00000200

	esMultiLine   = 0x0004
	esAutoVScroll = 0x0040
	esAutoHScroll = 0x0080
	esReadOnly    = 0x0800
	esPassword    = 0x0020
	esWantReturn  = 0x1000

	bsPushButton   = 0x0000
	bsAutoCheckBox = 0x0003
	bmGetCheck     = 0x00F0
	bmSetCheck     = 0x00F1
	bstChecked     = 1

	wmCommand = 0x0111
	wmClose   = 0x0010
	wmDestroy = 0x0002
	wmSetFont = 0x0030
	wmApp     = 0x8000
	wmRunUI   = wmApp + 77

	swHide    = 0
	swShow    = 5
	swRestore = 9

	colorWindow = 5
	mbOK        = 0x00000000
	mbIconInfo  = 0x00000040
	mbIconError = 0x00000010

	idTabHome   = 101
	idTabSet    = 102
	idBtnOrg    = 103
	idBtnSync   = 104
	idBtnRef    = 105
	idBtnAdd    = 106
	idBtnSearch = 107
	idBtnInbox  = 108
	idBtnAll    = 109
	idBtnPick   = 110
	idBtnSave   = 111
	idBtnTestAI = 112
	idBtnTestFS = 113
	idPreOllama = 114
	idPreLlama  = 115
	idPreDS     = 116
	idBtnTestDAV = 117
	idBtnFSCLI   = 118
)

type point struct{ X, Y int32 }

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type winControls struct {
	hwnd       uintptr
	font       uintptr
	statusLbl  uintptr
	homeCtrls  []uintptr
	setCtrls   []uintptr
	quickEdit  uintptr
	sourceEdit uintptr
	searchEdit uintptr
	resultEdit uintptr

	vaultEdit   uintptr
	inboxEdit   uintptr
	mocCheck    uintptr
	capCheck    uintptr
	hotkeyEdit  uintptr
	aiCheck     uintptr
	aiURLEdit   uintptr
	aiKeyEdit   uintptr
	aiModelEdit uintptr
	aiAutoCheck uintptr
	fsLongCheck uintptr
	fsAppIDEdit uintptr
	fsSecretEd  uintptr
	fsWikiCheck uintptr
	fsWikiSpcEd uintptr
	fsBitAppEd  uintptr
	fsBitTblEd  uintptr
	fsHookEdit  uintptr
	fsAutoCheck uintptr
	davCheck    uintptr
	davURLEdit  uintptr
	davUserEdit uintptr
	davPassEdit uintptr
	davAutoChk  uintptr
}

var (
	winCtrl   *AppController
	winUI     winControls
	winDPI    int32 = 96
	winReg    sync.Once
	uiTaskMu  sync.Mutex
	uiTasks   []func()
	forceQuit bool
)

func postUI(fn func()) {
	uiTaskMu.Lock()
	uiTasks = append(uiTasks, fn)
	uiTaskMu.Unlock()
	if winUI.hwnd != 0 {
		procPostMessageW.Call(winUI.hwnd, wmRunUI, 0, 0)
	}
}


func enableHighDPI() {
	// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 = (HANDLE)-4
	if procSetProcessDpiCtx.Find() == nil {
		ctxV2 := ^uintptr(3)
		r, _, _ := procSetProcessDpiCtx.Call(ctxV2)
		if r != 0 {
			return
		}
	}
	if procSetProcessDpiAware.Find() == nil {
		procSetProcessDpiAware.Call()
	}
}

func detectDPI(hwnd uintptr) int32 {
	if hwnd != 0 && procGetDpiForWindow.Find() == nil {
		if d, _, _ := procGetDpiForWindow.Call(hwnd); d >= 96 {
			return int32(d)
		}
	}
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d >= 96 {
			return int32(d)
		}
	}
	return 96
}

func sc(px int32) int32 {
	return (px*winDPI + 48) / 96
}

// RunMainWindow launches the pure-Go Win32 native controls window (zero CGO, zero browser).
func RunMainWindow(ctx context.Context, ctrl *AppController) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	enableHighDPI()
	winDPI = detectDPI(0)
	winCtrl = ctrl
	forceQuit = false

	hInst, _, _ := procGetModuleHandleW.Call(0)
	clsName, _ := syscall.UTF16PtrFromString("ClipKBNativeMainWindow")

	winReg.Do(func() {
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(mainWndProc),
			HInstance:     hInst,
			HbrBackground: colorWindow + 1,
			LpszClassName: clsName,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})

	title, _ := syscall.UTF16PtrFromString("ClipKB · 个人知识库 (Obsidian + AI + 飞书)")
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(title)),
		wsOverlappedWindow,
		uintptr(sc(120)), uintptr(sc(70)), uintptr(sc(880)), uintptr(sc(760)),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		<-ctx.Done()
		return
	}

	winUI.hwnd = hwnd
	if icoPath := assets.EnsureIconICOFile(); icoPath != "" {
		p, _ := syscall.UTF16PtrFromString(icoPath)
		if hIco, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), 1, 0, 0, 0x0010|0x0040); hIco != 0 {
			procSendMessageW.Call(hwnd, 0x0080, 0, hIco) // WM_SETICON ICON_SMALL
			procSendMessageW.Call(hwnd, 0x0080, 1, hIco) // WM_SETICON ICON_BIG
		}
	}
	winDPI = detectDPI(hwnd)
	fontH := -sc(15)
	fontName, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	winUI.font, _, _ = procCreateFontW.Call(
		uintptr(uint32(fontH)), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0, // CLEARTYPE_QUALITY=5
		uintptr(unsafe.Pointer(fontName)),
	)

	buildWinControls(hwnd, hInst)
	loadSettingsWin()
	switchWinTab(true)
	refreshHomeWin("", "")

	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)

	go func() {
		<-ctx.Done()
		forceQuit = true
		procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}()

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// ShowMainWindow restores and focuses the Win32 main window from the system tray.
func ShowMainWindow() {
	if winUI.hwnd != 0 {
		procShowWindow.Call(winUI.hwnd, swRestore)
		procShowWindow.Call(winUI.hwnd, swShow)
		procSetForegroundWindow.Call(winUI.hwnd)
	}
}

func makeCtrl(parent, hInst uintptr, class, text string, style, exStyle uint32, x, y, w, h, id int32) uintptr {
	c, _ := syscall.UTF16PtrFromString(class)
	t, _ := syscall.UTF16PtrFromString(text)
	hwnd, _, _ := procCreateWindowExW.Call(
		uintptr(exStyle), uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)),
		uintptr(wsChild|wsVisible|style),
		uintptr(sc(x)), uintptr(sc(y)), uintptr(sc(w)), uintptr(sc(h)),
		parent, uintptr(id), hInst, 0,
	)
	if hwnd != 0 && winUI.font != 0 {
		procSendMessageW.Call(hwnd, wmSetFont, winUI.font, 1)
	}
	return hwnd
}

func buildWinControls(hwnd, hInst uintptr) {
	// Top bar
	makeCtrl(hwnd, hInst, "BUTTON", "📚 知识库与检索", bsPushButton, 0, 14, 12, 140, 30, idTabHome)
	makeCtrl(hwnd, hInst, "BUTTON", "⚙️ 可视化设置", bsPushButton, 0, 162, 12, 130, 30, idTabSet)
	makeCtrl(hwnd, hInst, "BUTTON", "✨ AI 整理 Inbox", bsPushButton, 0, 520, 12, 130, 30, idBtnOrg)
	makeCtrl(hwnd, hInst, "BUTTON", "☁️ 同步云端", bsPushButton, 0, 658, 12, 105, 30, idBtnSync)
	makeCtrl(hwnd, hInst, "BUTTON", "🔄 刷新", bsPushButton, 0, 771, 12, 75, 30, idBtnRef)

	winUI.statusLbl = makeCtrl(hwnd, hInst, "STATIC", "正在加载...", 0, 0, 14, 48, 830, 22, 0)

	// === Home Controls ===
	addHome := func(h uintptr) uintptr { winUI.homeCtrls = append(winUI.homeCtrls, h); return h }
	addHome(makeCtrl(hwnd, hInst, "STATIC", "📥 快速录入 Inbox（默认独立 Markdown 存入 00-Inbox）：", 0, 0, 14, 78, 500, 20, 0))
	winUI.quickEdit = addHome(makeCtrl(hwnd, hInst, "EDIT", "", esMultiLine|esAutoVScroll|esWantReturn|wsVScroll|wsTabStop, wsExClientEdge, 14, 100, 832, 76, 0))
	winUI.sourceEdit = addHome(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 14, 184, 680, 28, 0))
	addHome(makeCtrl(hwnd, hInst, "BUTTON", "＋ 加入知识库", bsPushButton, 0, 704, 184, 142, 28, idBtnAdd))

	winUI.searchEdit = addHome(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 14, 224, 520, 28, 0))
	addHome(makeCtrl(hwnd, hInst, "BUTTON", "🔍 检索", bsPushButton, 0, 544, 224, 90, 28, idBtnSearch))
	addHome(makeCtrl(hwnd, hInst, "BUTTON", "只看 Inbox", bsPushButton, 0, 642, 224, 100, 28, idBtnInbox))
	addHome(makeCtrl(hwnd, hInst, "BUTTON", "全部笔记", bsPushButton, 0, 750, 224, 96, 28, idBtnAll))

	winUI.resultEdit = addHome(makeCtrl(hwnd, hInst, "EDIT", "", esMultiLine|esAutoVScroll|esReadOnly|wsVScroll, wsExClientEdge, 14, 262, 832, 360, 0))

	// === Settings Controls ===
	addSet := func(h uintptr) uintptr { winUI.setCtrls = append(winUI.setCtrls, h); return h }
	addSetRow := func(y int32, label string, isPass bool, w int32) uintptr {
		addSet(makeCtrl(hwnd, hInst, "STATIC", label, 0, 0, 14, y+4, 150, 22, 0))
		style := uint32(esAutoHScroll | wsTabStop)
		if isPass {
			style |= esPassword
		}
		return addSet(makeCtrl(hwnd, hInst, "EDIT", "", style, wsExClientEdge, 170, y, w, 26, 0))
	}

	winUI.vaultEdit = addSetRow(82, "Obsidian 仓库目录:", false, 560)
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "📁 浏览", bsPushButton, 0, 740, 82, 106, 26, idBtnPick))
	winUI.inboxEdit = addSetRow(116, "Inbox 文件夹:", false, 240)
	winUI.mocCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "归档后自动维护 _Index.md (MOC)", bsAutoCheckBox, 0, 170, 184, 300, 24, 0))
	winUI.capCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "启用鼠标划词悬浮按钮", bsAutoCheckBox, 0, 490, 184, 220, 24, 0))
	winUI.hotkeyEdit = addSetRow(216, "全局快捷键:", false, 240)

	winUI.aiCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "启用 AI 自动整理", bsAutoCheckBox, 0, 170, 256, 150, 24, 0))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "预设:Ollama", bsPushButton, 0, 330, 254, 100, 26, idPreOllama))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "预设:llama.cpp", bsPushButton, 0, 438, 254, 115, 26, idPreLlama))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "预设:DeepSeek", bsPushButton, 0, 561, 254, 115, 26, idPreDS))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "🧪 测试 AI", bsPushButton, 0, 740, 254, 106, 26, idBtnTestAI))
	winUI.aiURLEdit = addSetRow(288, "AI Base URL:", false, 676)
	winUI.aiKeyEdit = addSetRow(322, "AI API Key:", true, 300)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "模型名称:", 0, 0, 485, 326, 75, 22, 0))
	winUI.aiModelEdit = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 565, 322, 281, 26, 0))
	winUI.aiAutoCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "开启后台定时自动整理 Inbox", bsAutoCheckBox, 0, 170, 356, 260, 24, 0))

	winUI.fsLongCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "启用飞书官方长连接（WebSocket，免公网域名）", bsAutoCheckBox, 0, 170, 396, 360, 24, 0))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "🚀 一键授权", bsPushButton, 0, 622, 394, 110, 26, idBtnFSCLI))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "🧪 测试飞书", bsPushButton, 0, 740, 394, 106, 26, idBtnTestFS))
	winUI.fsAppIDEdit = addSetRow(428, "飞书 App ID:", false, 300)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "App Secret:", 0, 0, 485, 432, 80, 22, 0))
	winUI.fsSecretEd = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|esPassword|wsTabStop, wsExClientEdge, 565, 428, 281, 26, 0))
	winUI.fsWikiCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "飞书知识库 Wiki 自动建目录并写云文档", bsAutoCheckBox, 0, 170, 462, 300, 24, 0))
	addSet(makeCtrl(hwnd, hInst, "STATIC", "空间ID(可选):", 0, 0, 475, 466, 95, 22, 0))
	winUI.fsWikiSpcEd = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 575, 462, 271, 26, 0))
	winUI.fsBitAppEd = addSetRow(496, "多维表格(可选):", false, 200)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "Table:", 0, 0, 380, 500, 45, 22, 0))
	winUI.fsBitTblEd = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 430, 496, 150, 26, 0))
	addSet(makeCtrl(hwnd, hInst, "STATIC", "Webhook:", 0, 0, 590, 500, 68, 22, 0))
	winUI.fsHookEdit = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 662, 496, 184, 26, 0))
	winUI.fsAutoCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "新收录或 AI 归档后自动同步到飞书", bsAutoCheckBox, 0, 170, 530, 320, 24, 0))

	winUI.davCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "启用 WebDAV 云同步（自动忽略 Inbox，仅传正式目录）", bsAutoCheckBox, 0, 170, 560, 420, 24, 0))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "🧪 测试 WebDAV", bsPushButton, 0, 725, 558, 121, 26, idBtnTestDAV))
	winUI.davURLEdit = addSetRow(590, "WebDAV 地址:", false, 676)
	winUI.davUserEdit = addSetRow(622, "WebDAV 用户名:", false, 300)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "应用密码:", 0, 0, 485, 626, 75, 22, 0))
	winUI.davPassEdit = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|esPassword|wsTabStop, wsExClientEdge, 565, 622, 281, 26, 0))
	winUI.davAutoChk = addSet(makeCtrl(hwnd, hInst, "BUTTON", "AI 归档后自动上传到 WebDAV", bsAutoCheckBox, 0, 170, 654, 300, 22, 0))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "💾 保存配置并立即生效（实时热重载，无需重启）", bsPushButton, 0, 170, 684, 420, 34, idBtnSave))
}

func switchWinTab(home bool) {
	hShow, sShow := uintptr(swShow), uintptr(swHide)
	if !home {
		hShow, sShow = swHide, swShow
	}
	for _, h := range winUI.homeCtrls {
		procShowWindow.Call(h, hShow)
	}
	for _, h := range winUI.setCtrls {
		procShowWindow.Call(h, sShow)
	}
}

func setText(h uintptr, s string) {
	p, _ := syscall.UTF16PtrFromString(s)
	procSetWindowTextW.Call(h, uintptr(unsafe.Pointer(p)))
}

func getText(h uintptr) string {
	n, _, _ := procGetWindowTextLength.Call(h)
	if n == 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	procGetWindowTextW.Call(h, uintptr(unsafe.Pointer(&buf[0])), n+1)
	return strings.TrimSpace(syscall.UTF16ToString(buf))
}

func setCheck(h uintptr, on bool) {
	v := uintptr(0)
	if on {
		v = bstChecked
	}
	procSendMessageW.Call(h, bmSetCheck, v, 0)
}

func getCheck(h uintptr) bool {
	r, _, _ := procSendMessageW.Call(h, bmGetCheck, 0, 0)
	return r == bstChecked
}

func msgBox(title, body string, isErr bool) {
	t, _ := syscall.UTF16PtrFromString(title)
	b, _ := syscall.UTF16PtrFromString(body)
	flags := uintptr(mbOK | mbIconInfo)
	if isErr {
		flags = uintptr(mbOK | mbIconError)
	}
	procMessageBoxW.Call(winUI.hwnd, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), flags)
}

func refreshHomeWin(query, tag string) {
	if winCtrl == nil {
		return
	}
	setText(winUI.statusLbl, winCtrl.StatsText())
	hits, err := winCtrl.Search(query, "", tag)
	if err != nil {
		setText(winUI.resultEdit, "读取失败: "+err.Error())
		return
	}
	setText(winUI.resultEdit, FormatHits(hits))
}

func loadSettingsWin() {
	c := winCtrl.GetConfig()
	setText(winUI.vaultEdit, c.Obsidian.VaultPath)
	setText(winUI.inboxEdit, c.Obsidian.InboxFolder)
	setCheck(winUI.mocCheck, c.Obsidian.UpdateMOC)
	setCheck(winUI.capCheck, c.Capture.Enabled)
	setText(winUI.hotkeyEdit, c.Capture.Hotkey)
	setCheck(winUI.aiCheck, c.AI.Enabled)
	setText(winUI.aiURLEdit, c.AI.BaseURL)
	setText(winUI.aiKeyEdit, c.AI.APIKey)
	setText(winUI.aiModelEdit, c.AI.Model)
	setCheck(winUI.aiAutoCheck, c.AI.AutoOrganize)
	setCheck(winUI.fsLongCheck, c.Feishu.LongConnection)
	setText(winUI.fsAppIDEdit, c.Feishu.AppID)
	setText(winUI.fsSecretEd, c.Feishu.AppSecret)
	setCheck(winUI.fsWikiCheck, c.Feishu.WikiEnabled)
	setText(winUI.fsWikiSpcEd, c.Feishu.WikiSpaceID)
	setText(winUI.fsBitAppEd, c.Feishu.BitableAppToken)
	setText(winUI.fsBitTblEd, c.Feishu.BitableTableID)
	setText(winUI.fsHookEdit, c.Feishu.WebhookURL)
	setCheck(winUI.fsAutoCheck, c.Feishu.AutoSync)
	setCheck(winUI.davCheck, c.WebDAV.Enabled)
	setText(winUI.davURLEdit, c.WebDAV.URL)
	setText(winUI.davUserEdit, c.WebDAV.Username)
	setText(winUI.davPassEdit, c.WebDAV.Password)
	setCheck(winUI.davAutoChk, c.WebDAV.AutoSync)
}

func collectWinConfig() *config.Config {
	base := winCtrl.GetConfig()
	base.Obsidian.VaultPath = getText(winUI.vaultEdit)
	base.Obsidian.InboxFolder = getText(winUI.inboxEdit)
	base.Obsidian.UpdateMOC = getCheck(winUI.mocCheck)
	base.Capture.Enabled = getCheck(winUI.capCheck)
	if hk := getText(winUI.hotkeyEdit); hk != "" {
		base.Capture.Hotkey = hk
	}
	base.AI.Enabled = getCheck(winUI.aiCheck)
	base.AI.BaseURL = getText(winUI.aiURLEdit)
	base.AI.APIKey = getText(winUI.aiKeyEdit)
	base.AI.Model = getText(winUI.aiModelEdit)
	base.AI.AutoOrganize = getCheck(winUI.aiAutoCheck)
	base.Feishu.LongConnection = getCheck(winUI.fsLongCheck)
	base.Feishu.AppID = getText(winUI.fsAppIDEdit)
	base.Feishu.AppSecret = getText(winUI.fsSecretEd)
	base.Feishu.WikiEnabled = getCheck(winUI.fsWikiCheck)
	base.Feishu.WikiSpaceID = getText(winUI.fsWikiSpcEd)
	base.Feishu.BitableAppToken = getText(winUI.fsBitAppEd)
	base.Feishu.BitableTableID = getText(winUI.fsBitTblEd)
	base.Feishu.WebhookURL = getText(winUI.fsHookEdit)
	base.Feishu.AutoSync = getCheck(winUI.fsAutoCheck)
	base.WebDAV.Enabled = getCheck(winUI.davCheck)
	base.WebDAV.URL = getText(winUI.davURLEdit)
	base.WebDAV.Username = getText(winUI.davUserEdit)
	base.WebDAV.Password = getText(winUI.davPassEdit)
	base.WebDAV.AutoSync = getCheck(winUI.davAutoChk)
	_ = strconv.Itoa(0)
	return base
}

func mainWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmRunUI:
		uiTaskMu.Lock()
		tasks := uiTasks
		uiTasks = nil
		uiTaskMu.Unlock()
		for _, fn := range tasks {
			fn()
		}
		return 0
	case wmCommand:
		switch uint32(wParam & 0xFFFF) {
		case idTabHome:
			switchWinTab(true)
			refreshHomeWin(getText(winUI.searchEdit), "")
		case idTabSet:
			loadSettingsWin()
			switchWinTab(false)
		case idBtnAdd:
			txt := getText(winUI.quickEdit)
			if txt == "" {
				msgBox("提示", "录入内容不能为空", true)
				return 0
			}
			if _, err := winCtrl.AddInbox(txt, getText(winUI.sourceEdit)); err != nil {
				msgBox("录入失败", err.Error(), true)
				return 0
			}
			setText(winUI.quickEdit, "")
			refreshHomeWin(getText(winUI.searchEdit), "")
		case idBtnSearch, idBtnRef:
			refreshHomeWin(getText(winUI.searchEdit), "")
		case idBtnInbox:
			refreshHomeWin(getText(winUI.searchEdit), "inbox")
		case idBtnAll:
			setText(winUI.searchEdit, "")
			refreshHomeWin("", "")
		case idBtnOrg:
			setText(winUI.statusLbl, "✨ 正在调用 AI 整理 Inbox...")
			go func() {
				cnt, errs := winCtrl.OrganizeInbox()
				postUI(func() {
					refreshHomeWin(getText(winUI.searchEdit), "")
					if len(errs) > 0 && cnt == 0 {
						msgBox("AI 整理失败", errs[0].Error(), true)
					} else {
						msgBox("AI 整理完成", fmt.Sprintf("成功归档 %d 条笔记（失败 %d 条）", cnt, len(errs)), false)
					}
				})
			}()
		case idBtnSync:
			setText(winUI.statusLbl, "☁️ 正在同步到飞书...")
			go func() {
				n, err := winCtrl.SyncFeishu()
				postUI(func() {
					refreshHomeWin(getText(winUI.searchEdit), "")
					if err != nil {
						msgBox("飞书同步失败", err.Error(), true)
					} else {
						msgBox("飞书同步完成", fmt.Sprintf("共同步 %d 条笔记", n), false)
					}
				})
			}()
		case idBtnPick:
			go func() {
				if p, err := server.PickFolderDialog(getText(winUI.vaultEdit)); err == nil && p != "" {
					postUI(func() { setText(winUI.vaultEdit, p) })
				}
			}()
		case idBtnSave:
			cfg := collectWinConfig()
			if err := winCtrl.SaveConfig(cfg); err != nil {
				msgBox("保存失败", err.Error(), true)
				return 0
			}
			refreshHomeWin("", "")
			msgBox("保存成功", "配置已保存并实时生效，无需重启！", false)
		case idBtnTestAI:
			cfg := collectWinConfig()
			setText(winUI.statusLbl, "🧪 正在测试 AI 连接...")
			go func() {
				m, err := winCtrl.TestAI(cfg.AI)
				postUI(func() {
					setText(winUI.statusLbl, winCtrl.StatsText())
					if err != nil {
						msgBox("AI 连接失败", err.Error(), true)
					} else {
						msgBox("AI 测试通过", m, false)
					}
				})
			}()
		case idBtnTestFS:
			cfg := collectWinConfig()
			setText(winUI.statusLbl, "🧪 正在测试飞书凭据...")
			go func() {
				m, err := winCtrl.TestFeishu(cfg.Feishu)
				postUI(func() {
					setText(winUI.statusLbl, winCtrl.StatsText())
					if err != nil {
						msgBox("飞书验证失败", err.Error(), true)
					} else {
						msgBox("飞书验证通过", m, false)
					}
				})
			}()
		case idBtnTestDAV:
			cfg := collectWinConfig()
			setText(winUI.statusLbl, "🧪 正在测试 WebDAV 连接...")
			go func() {
				m, err := winCtrl.TestWebDAV(cfg.WebDAV)
				postUI(func() {
					setText(winUI.statusLbl, winCtrl.StatsText())
					if err != nil {
						msgBox("WebDAV 连接失败", err.Error(), true)
					} else {
						msgBox("WebDAV 测试通过", m, false)
					}
				})
			}()
		case idBtnFSCLI:
			setText(winUI.statusLbl, "🚀 正在启动飞书 CLI 自动化授权，请留意浏览器弹窗...")
			go func() {
				res, err := winCtrl.ConnectFeishuCLI(func(st string) {
					postUI(func() { setText(winUI.statusLbl, "🚀 "+st) })
				})
				postUI(func() {
					loadSettingsWin()
					setText(winUI.statusLbl, winCtrl.StatsText())
					if err != nil {
						msgBox("飞书 CLI 授权未完成", err.Error(), true)
					} else {
						msgBox("飞书授权成功", res.Summary, false)
					}
				})
			}()
		case idPreOllama:
			setCheck(winUI.aiCheck, true)
			setText(winUI.aiURLEdit, "http://127.0.0.1:11434/v1")
			setText(winUI.aiKeyEdit, "ollama")
			setText(winUI.aiModelEdit, "qwen2.5:7b")
		case idPreLlama:
			setCheck(winUI.aiCheck, true)
			setText(winUI.aiURLEdit, "http://127.0.0.1:18103/v1")
			setText(winUI.aiKeyEdit, "local")
			setText(winUI.aiModelEdit, "qwen")
		case idPreDS:
			setCheck(winUI.aiCheck, true)
			setText(winUI.aiURLEdit, "https://api.deepseek.com/v1")
			setText(winUI.aiModelEdit, "deepseek-chat")
		}
		return 0
	case wmClose:
		if !forceQuit {
			// Hide to Windows system tray instead of exiting background capture!
			procShowWindow.Call(hwnd, swHide)
			return 0
		}
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}
