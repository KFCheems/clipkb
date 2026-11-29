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
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procUpdateWindow        = user32.NewProc("UpdateWindow")
	procInvalidateRect      = user32.NewProc("InvalidateRect")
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
	procBeginPaint          = user32.NewProc("BeginPaint")
	procEndPaint            = user32.NewProc("EndPaint")
	procFillRect            = user32.NewProc("FillRect")
	procDrawTextW           = user32.NewProc("DrawTextW")

	procCreateFontW      = gdi32.NewProc("CreateFontW")
	procCreateSolidBrush = gdi32.NewProc("CreateSolidBrush")
	procCreatePen        = gdi32.NewProc("CreatePen")
	procSelectObject     = gdi32.NewProc("SelectObject")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procRoundRect        = gdi32.NewProc("RoundRect")
	procSetBkMode        = gdi32.NewProc("SetBkMode")
	procSetBkColor       = gdi32.NewProc("SetBkColor")
	procSetTextColor     = gdi32.NewProc("SetTextColor")

	procGetModuleHandleW = kernel32.NewProc("GetModuleHandleW")
	procRtlMoveMemory    = kernel32.NewProc("RtlMoveMemory")
	procDwmSetWindowAttr = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	wsOverlappedWindow = 0x00CF0000
	wsChild            = 0x40000000
	wsVisible          = 0x10000000
	wsTabStop          = 0x00010000
	wsVScroll          = 0x00200000
	wsExClientEdge     = 0x00000200

	esMultiLine   = 0x0004
	esAutoVScroll = 0x0040
	esAutoHScroll = 0x0080
	esReadOnly    = 0x0800
	esPassword    = 0x0020
	esWantReturn  = 0x1000

	bsOwnerDraw    = 0x000B
	bsAutoCheckBox = 0x0003
	bmGetCheck     = 0x00F0
	bmSetCheck     = 0x00F1
	bstChecked     = 1

	wmCommand        = 0x0111
	wmClose          = 0x0010
	wmDestroy        = 0x0002
	wmPaint          = 0x000F
	wmDrawItem       = 0x002B
	wmSetFont        = 0x0030
	wmCtlColorEdit   = 0x0133
	wmCtlColorBtn    = 0x0135
	wmCtlColorStatic = 0x0138
	wmApp            = 0x8000
	wmRunUI          = wmApp + 77

	swHide    = 0
	swShow    = 5
	swRestore = 9

	dtCenter     = 0x00000001
	dtVCenter    = 0x00000004
	dtSingleLine = 0x00000020
	odsSelected  = 0x0001

	mbOK        = 0x00000000
	mbIconInfo  = 0x00000040
	mbIconError = 0x00000010

	// Color palette (Win32 COLORREF = 0x00BBGGRR)
	clrCanvas      = 0x00F5F2EE // Soft cool off-white (#EEF2F5)
	clrHeaderBg    = 0x002B1E14 // Deep midnight slate (#141E2B)
	clrCardBg      = 0x00FFFFFF // Crisp pure white card (#FFFFFF)
	clrCardBorder  = 0x00E1D5CB // Subtle slate border (#CBD5E1)
	clrTextDark    = 0x002A1E14 // Rich charcoal text (#141E2A)
	clrTextMuted   = 0x00786454 // Muted slate text (#546478)
	clrIndigo      = 0x00E5464F // Primary Indigo (#4F46E5)
	clrIndigoDark  = 0x00CA3843 // Pressed Indigo (#4338CA)
	clrViolet      = 0x00ED3A7C // AI Violet (#7C3AED)
	clrVioletDark  = 0x00D9286D // Pressed Violet
	clrFeishuBlue  = 0x00EB6325 // Feishu Blue (#2563EB)
	clrFeishuDark  = 0x00D84E1D // Pressed Blue
	clrEmerald     = 0x00699605 // Sync Emerald (#059669)
	clrEmeraldDark = 0x00577804 // Pressed Emerald
	clrTabInactive = 0x00473629 // Dark slate inactive tab (#293647)
	clrSecBtnBg    = 0x00FFFFFF // Clean white secondary button
	clrSecBtnPress = 0x00F1E8E2 // Pressed secondary button

	idTabHome    = 101
	idTabSet     = 102
	idBtnOrg     = 103
	idBtnSync    = 104
	idBtnRef     = 105
	idBtnAdd     = 106
	idBtnSearch  = 107
	idBtnInbox   = 108
	idBtnAll     = 109
	idBtnPick    = 110
	idBtnSave    = 111
	idBtnTestAI  = 112
	idBtnTestFS  = 113
	idPreOllama  = 114
	idPreLlama   = 115
	idPreDS      = 116
	idBtnTestDAV = 117
	idBtnFSCLI   = 118
)

type point struct{ X, Y int32 }

type rect struct {
	Left, Top, Right, Bottom int32
}

type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     rect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type drawItemStruct struct {
	CtlType    uint32
	CtlID      uint32
	ItemID     uint32
	ItemAction uint32
	ItemState  uint32
	HwndItem   uintptr
	Hdc        uintptr
	RcItem     rect
	ItemData   uintptr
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
	hwnd        uintptr
	font        uintptr
	fontBold    uintptr
	brushCanvas uintptr
	brushCard   uintptr
	brushHeader uintptr
	isHomeTab   bool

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

func enableHighDPI() {
	if procSetProcessDpiCtx.Find() == nil {
		ctxV2 := ^uintptr(3) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
		if r, _, _ := procSetProcessDpiCtx.Call(ctxV2); r != 0 {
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

func postUI(fn func()) {
	uiTaskMu.Lock()
	uiTasks = append(uiTasks, fn)
	uiTaskMu.Unlock()
	if winUI.hwnd != 0 {
		procPostMessageW.Call(winUI.hwnd, wmRunUI, 0, 0)
	}
}

// RunMainWindow launches the pure-Go Win32 modern layered native UI (zero CGO, zero browser).
func RunMainWindow(ctx context.Context, ctrl *AppController) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	enableHighDPI()
	winDPI = detectDPI(0)
	winCtrl = ctrl
	forceQuit = false

	winUI.brushCanvas, _, _ = procCreateSolidBrush.Call(clrCanvas)
	winUI.brushCard, _, _ = procCreateSolidBrush.Call(clrCardBg)
	winUI.brushHeader, _, _ = procCreateSolidBrush.Call(clrHeaderBg)

	hInst, _, _ := procGetModuleHandleW.Call(0)
	clsName, _ := syscall.UTF16PtrFromString("ClipKBNativeMainWindow")

	winReg.Do(func() {
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(mainWndProc),
			HInstance:     hInst,
			HbrBackground: winUI.brushCanvas,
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
		uintptr(sc(110)), uintptr(sc(45)), uintptr(sc(900)), uintptr(sc(775)),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		<-ctx.Done()
		return
	}

	winUI.hwnd = hwnd
	winDPI = detectDPI(hwnd)

	// Enable Windows 11 dark titlebar (matches our midnight-slate header) + rounded corners
	if procDwmSetWindowAttr.Find() == nil {
		dark := int32(1)
		procDwmSetWindowAttr.Call(hwnd, 20, uintptr(unsafe.Pointer(&dark)), 4)
		round := int32(2)
		procDwmSetWindowAttr.Call(hwnd, 33, uintptr(unsafe.Pointer(&round)), 4)
	}

	if icoPath := assets.EnsureIconICOFile(); icoPath != "" {
		p, _ := syscall.UTF16PtrFromString(icoPath)
		if hIco, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), 1, 0, 0, 0x0010|0x0040); hIco != 0 {
			procSendMessageW.Call(hwnd, 0x0080, 0, hIco)
			procSendMessageW.Call(hwnd, 0x0080, 1, hIco)
		}
	}

	fontName, _ := syscall.UTF16PtrFromString("Microsoft YaHei UI")
	fh := -sc(15)
	winUI.font, _, _ = procCreateFontW.Call(
		uintptr(uint32(fh)), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(fontName)),
	)
	fhBold := -sc(15)
	winUI.fontBold, _, _ = procCreateFontW.Call(
		uintptr(uint32(fhBold)), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 5, 0,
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

func makeCtrl(parent, hInst uintptr, class, text string, style, exStyle uint32, x, y, w, h, id int32, bold bool) uintptr {
	c, _ := syscall.UTF16PtrFromString(class)
	t, _ := syscall.UTF16PtrFromString(text)
	hwnd, _, _ := procCreateWindowExW.Call(
		uintptr(exStyle), uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(t)),
		uintptr(wsChild|wsVisible|style),
		uintptr(sc(x)), uintptr(sc(y)), uintptr(sc(w)), uintptr(sc(h)),
		parent, uintptr(id), hInst, 0,
	)
	if hwnd != 0 {
		f := winUI.font
		if bold {
			f = winUI.fontBold
		}
		if f != 0 {
			procSendMessageW.Call(hwnd, wmSetFont, f, 1)
		}
	}
	return hwnd
}

func buildWinControls(hwnd, hInst uintptr) {
	// Top midnight-slate header bar (y = 0..56)
	makeCtrl(hwnd, hInst, "BUTTON", "📚 知识库与检索", bsOwnerDraw, 0, 16, 12, 146, 32, idTabHome, true)
	makeCtrl(hwnd, hInst, "BUTTON", "⚙️ 可视化设置", bsOwnerDraw, 0, 170, 12, 134, 32, idTabSet, true)
	makeCtrl(hwnd, hInst, "BUTTON", "✨ AI 整理 Inbox", bsOwnerDraw, 0, 520, 12, 138, 32, idBtnOrg, true)
	makeCtrl(hwnd, hInst, "BUTTON", "☁️ 同步云端", bsOwnerDraw, 0, 666, 12, 110, 32, idBtnSync, true)
	makeCtrl(hwnd, hInst, "BUTTON", "🔄 刷新", bsOwnerDraw, 0, 784, 12, 80, 32, idBtnRef, false)

	// Status bar on cool canvas (y = 64..86)
	winUI.statusLbl = makeCtrl(hwnd, hInst, "STATIC", "正在加载...", 0, 0, 18, 66, 846, 22, 0, false)

	// === Home Tab Cards ===
	addHome := func(h uintptr) uintptr { winUI.homeCtrls = append(winUI.homeCtrls, h); return h }
	// Card 1: Quick Inbox (y = 96..238)
	addHome(makeCtrl(hwnd, hInst, "STATIC", "📥 快速录入 Inbox（默认独立 Markdown 存入本地收件箱）", 0, 0, 32, 108, 560, 22, 0, true))
	winUI.quickEdit = addHome(makeCtrl(hwnd, hInst, "EDIT", "", esMultiLine|esAutoVScroll|esWantReturn|wsVScroll|wsTabStop, wsExClientEdge, 32, 134, 818, 60, 0, false))
	winUI.sourceEdit = addHome(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 32, 200, 660, 28, 0, false))
	addHome(makeCtrl(hwnd, hInst, "BUTTON", "＋ 加入知识库", bsOwnerDraw, 0, 702, 200, 148, 28, idBtnAdd, true))

	// Card 2: Search & Notes (y = 252..718)
	addHome(makeCtrl(hwnd, hInst, "STATIC", "🔍 全文检索与知识库列表", 0, 0, 32, 264, 300, 22, 0, true))
	winUI.searchEdit = addHome(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 32, 292, 502, 28, 0, false))
	addHome(makeCtrl(hwnd, hInst, "BUTTON", "🔍 检索", bsOwnerDraw, 0, 542, 292, 92, 28, idBtnSearch, true))
	addHome(makeCtrl(hwnd, hInst, "BUTTON", "只看 Inbox", bsOwnerDraw, 0, 642, 292, 100, 28, idBtnInbox, false))
	addHome(makeCtrl(hwnd, hInst, "BUTTON", "全部笔记", bsOwnerDraw, 0, 750, 292, 100, 28, idBtnAll, false))
	winUI.resultEdit = addHome(makeCtrl(hwnd, hInst, "EDIT", "", esMultiLine|esAutoVScroll|esReadOnly|wsVScroll, wsExClientEdge, 32, 328, 818, 376, 0, false))

	// === Settings Tab Cards ===
	addSet := func(h uintptr) uintptr { winUI.setCtrls = append(winUI.setCtrls, h); return h }
	addSetRow := func(y int32, label string, isPass bool, w int32) uintptr {
		addSet(makeCtrl(hwnd, hInst, "STATIC", label, 0, 0, 32, y+4, 134, 22, 0, false))
		style := uint32(esAutoHScroll | wsTabStop)
		if isPass {
			style |= esPassword
		}
		return addSet(makeCtrl(hwnd, hInst, "EDIT", "", style, wsExClientEdge, 170, y, w, 26, 0, false))
	}

	// Card S1: Obsidian & Capture (y = 94..228)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "🗂️ Obsidian 本地仓库与划词", 0, 0, 32, 102, 320, 22, 0, true))
	winUI.vaultEdit = addSetRow(128, "仓库目录:", false, 560)
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "📁 浏览", bsOwnerDraw, 0, 738, 128, 112, 26, idBtnPick, false))
	winUI.inboxEdit = addSetRow(160, "Inbox 目录:", false, 200)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "快捷键:", 0, 0, 386, 164, 58, 22, 0, false))
	winUI.hotkeyEdit = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 448, 160, 130, 26, 0, false))
	winUI.capCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "启用鼠标划词徽标", bsAutoCheckBox, 0, 594, 162, 180, 24, 0, false))
	winUI.mocCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "AI 归档后自动更新分类 _Index.md (MOC)", bsAutoCheckBox, 0, 170, 194, 340, 24, 0, false))

	// Card S2: AI Auto-Organize (y = 240..378)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "✨ AI 自动分类整理（本地自动识别/新建目录）", 0, 0, 32, 248, 360, 22, 0, true))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "Ollama", bsOwnerDraw, 0, 412, 246, 78, 25, idPreOllama, false))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "llama.cpp", bsOwnerDraw, 0, 496, 246, 86, 25, idPreLlama, false))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "DeepSeek", bsOwnerDraw, 0, 588, 246, 86, 25, idPreDS, false))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "🧪 测试 AI", bsOwnerDraw, 0, 738, 246, 112, 25, idBtnTestAI, true))
	winUI.aiURLEdit = addSetRow(278, "AI Base URL:", false, 680)
	winUI.aiKeyEdit = addSetRow(310, "AI API Key:", true, 300)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "模型名称:", 0, 0, 484, 314, 72, 22, 0, false))
	winUI.aiModelEdit = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 560, 310, 290, 26, 0, false))
	winUI.aiCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "启用 AI 整理", bsAutoCheckBox, 0, 170, 344, 140, 24, 0, false))
	winUI.aiAutoCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "开启后台定时自动整理 Inbox", bsAutoCheckBox, 0, 326, 344, 260, 24, 0, false))

	// Card S3: Feishu Integration (y = 390..548)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "☁️ 飞书接入（CLI 一键授权 / 知识库 Wiki / 长连接）", 0, 0, 32, 398, 420, 22, 0, true))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "🚀 一键授权", bsOwnerDraw, 0, 616, 396, 114, 25, idBtnFSCLI, true))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "🧪 测试飞书", bsOwnerDraw, 0, 738, 396, 112, 25, idBtnTestFS, true))
	winUI.fsAppIDEdit = addSetRow(428, "飞书 App ID:", false, 300)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "App Secret:", 0, 0, 480, 432, 82, 22, 0, false))
	winUI.fsSecretEd = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|esPassword|wsTabStop, wsExClientEdge, 566, 428, 284, 26, 0, false))
	winUI.fsWikiCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "知识库 Wiki 自动建目录写文档", bsAutoCheckBox, 0, 170, 460, 260, 24, 0, false))
	addSet(makeCtrl(hwnd, hInst, "STATIC", "空间ID(可空):", 0, 0, 442, 464, 92, 22, 0, false))
	winUI.fsWikiSpcEd = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 538, 460, 312, 26, 0, false))
	winUI.fsBitAppEd = addSetRow(492, "多维表格(选填):", false, 190)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "Table:", 0, 0, 370, 496, 44, 22, 0, false))
	winUI.fsBitTblEd = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 418, 492, 142, 26, 0, false))
	addSet(makeCtrl(hwnd, hInst, "STATIC", "Webhook:", 0, 0, 568, 496, 68, 22, 0, false))
	winUI.fsHookEdit = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|wsTabStop, wsExClientEdge, 640, 492, 210, 26, 0, false))
	winUI.fsLongCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "启用飞书长连接（免公网）", bsAutoCheckBox, 0, 170, 522, 230, 22, 0, false))
	winUI.fsAutoCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "AI 归档后自动同步飞书（忽略 Inbox）", bsAutoCheckBox, 0, 415, 522, 290, 22, 0, false))

	// Card S4: WebDAV Cloud Sync (y = 560..672)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "🌐 WebDAV 云同步（坚果云 / Alist / NAS，自动忽略 Inbox）", 0, 0, 32, 568, 460, 22, 0, true))
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "🧪 测试 WebDAV", bsOwnerDraw, 0, 720, 566, 130, 25, idBtnTestDAV, true))
	winUI.davURLEdit = addSetRow(596, "WebDAV 地址:", false, 680)
	winUI.davUserEdit = addSetRow(628, "用户名 / 邮箱:", false, 290)
	addSet(makeCtrl(hwnd, hInst, "STATIC", "应用密码:", 0, 0, 472, 632, 72, 22, 0, false))
	winUI.davPassEdit = addSet(makeCtrl(hwnd, hInst, "EDIT", "", esAutoHScroll|esPassword|wsTabStop, wsExClientEdge, 548, 628, 302, 26, 0, false))
	winUI.davCheck = addSet(makeCtrl(hwnd, hInst, "BUTTON", "启用 WebDAV 同步", bsAutoCheckBox, 0, 170, 656, 180, 20, 0, false))
	winUI.davAutoChk = addSet(makeCtrl(hwnd, hInst, "BUTTON", "AI 归档后自动上传", bsAutoCheckBox, 0, 365, 656, 200, 20, 0, false))

	// Bottom Save Bar
	addSet(makeCtrl(hwnd, hInst, "BUTTON", "💾 保存配置并立即生效（实时热重载，无需重启）", bsOwnerDraw, 0, 220, 686, 440, 36, idBtnSave, true))
}

func switchWinTab(home bool) {
	winUI.isHomeTab = home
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
	procInvalidateRect.Call(winUI.hwnd, 0, 1)
}

func paintBackgroundAndCards(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))

	// 1. Canvas fill
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ps.RcPaint)), winUI.brushCanvas)

	// 2. Top dark-slate header band
	hdrRect := rect{0, 0, sc(1600), sc(56)}
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&hdrRect)), winUI.brushHeader)

	// Accent strip under header
	accentBrush, _, _ := procCreateSolidBrush.Call(clrIndigo)
	stripRect := rect{0, sc(56), sc(1600), sc(59)}
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&stripRect)), accentBrush)
	procDeleteObject.Call(accentBrush)

	// 3. Draw white rounded cards with semantic colored left-accent bars
	drawCard := func(x, y, w, h int32, accent uint32) {
		pen, _, _ := procCreatePen.Call(0, 1, clrCardBorder)
		oldB, _, _ := procSelectObject.Call(hdc, winUI.brushCard)
		oldP, _, _ := procSelectObject.Call(hdc, pen)
		procRoundRect.Call(hdc, uintptr(sc(x)), uintptr(sc(y)), uintptr(sc(x+w)), uintptr(sc(y+h)), uintptr(sc(10)), uintptr(sc(10)))
		procSelectObject.Call(hdc, oldB)
		procSelectObject.Call(hdc, oldP)
		procDeleteObject.Call(pen)

		ab, _, _ := procCreateSolidBrush.Call(uintptr(accent))
		ar := rect{sc(x), sc(y + 8), sc(x + 4), sc(y + h - 8)}
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ar)), ab)
		procDeleteObject.Call(ab)
	}

	if winUI.isHomeTab {
		drawCard(16, 96, 850, 144, clrIndigo)
		drawCard(16, 252, 850, 466, clrEmerald)
	} else {
		drawCard(16, 94, 850, 134, clrIndigo)
		drawCard(16, 240, 850, 138, clrViolet)
		drawCard(16, 390, 850, 160, clrFeishuBlue)
		drawCard(16, 560, 850, 120, clrEmerald)
	}

	procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
}

func drawModernButton(dis *drawItemStruct) {
	pressed := (dis.ItemState & odsSelected) != 0
	var bg, border, fg uint32 = clrSecBtnBg, clrCardBorder, clrTextDark

	switch dis.CtlID {
	case idTabHome:
		if winUI.isHomeTab {
			bg, border, fg = clrIndigo, clrIndigo, 0x00FFFFFF
		} else {
			bg, border, fg = clrTabInactive, clrTabInactive, 0x00E2D8CE
		}
	case idTabSet:
		if !winUI.isHomeTab {
			bg, border, fg = clrIndigo, clrIndigo, 0x00FFFFFF
		} else {
			bg, border, fg = clrTabInactive, clrTabInactive, 0x00E2D8CE
		}
	case idBtnAdd, idBtnSave, idBtnSearch:
		bg, border, fg = clrIndigo, clrIndigo, 0x00FFFFFF
		if pressed {
			bg = clrIndigoDark
		}
	case idBtnOrg, idBtnTestAI:
		bg, border, fg = clrViolet, clrViolet, 0x00FFFFFF
		if pressed {
			bg = clrVioletDark
		}
	case idBtnFSCLI, idBtnTestFS:
		bg, border, fg = clrFeishuBlue, clrFeishuBlue, 0x00FFFFFF
		if pressed {
			bg = clrFeishuDark
		}
	case idBtnSync, idBtnTestDAV:
		bg, border, fg = clrEmerald, clrEmerald, 0x00FFFFFF
		if pressed {
			bg = clrEmeraldDark
		}
	case idBtnRef:
		bg, border, fg = clrTabInactive, 0x00665242, 0x00FFFFFF
	default:
		if pressed {
			bg = clrSecBtnPress
		}
	}

	brush, _, _ := procCreateSolidBrush.Call(uintptr(bg))
	pen, _, _ := procCreatePen.Call(0, 1, uintptr(border))
	oldB, _, _ := procSelectObject.Call(dis.Hdc, brush)
	oldP, _, _ := procSelectObject.Call(dis.Hdc, pen)
	procRoundRect.Call(dis.Hdc,
		uintptr(dis.RcItem.Left), uintptr(dis.RcItem.Top),
		uintptr(dis.RcItem.Right), uintptr(dis.RcItem.Bottom),
		uintptr(sc(8)), uintptr(sc(8)),
	)
	procSelectObject.Call(dis.Hdc, oldB)
	procSelectObject.Call(dis.Hdc, oldP)
	procDeleteObject.Call(brush)
	procDeleteObject.Call(pen)

	procSetBkMode.Call(dis.Hdc, 1) // TRANSPARENT
	procSetTextColor.Call(dis.Hdc, uintptr(fg))
	label := getText(dis.HwndItem)
	if label != "" {
		u16, _ := syscall.UTF16FromString(label)
		procDrawTextW.Call(dis.Hdc, uintptr(unsafe.Pointer(&u16[0])), uintptr(len(u16)-1), uintptr(unsafe.Pointer(&dis.RcItem)), dtCenter|dtVCenter|dtSingleLine)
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
	case wmPaint:
		paintBackgroundAndCards(hwnd)
		return 0
	case wmDrawItem:
		if lParam != 0 {
			var dis drawItemStruct
			procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&dis)), lParam, unsafe.Sizeof(dis))
			drawModernButton(&dis)
			return 1
		}
	case wmCtlColorStatic, wmCtlColorBtn:
		hdc := wParam
		if lParam == winUI.statusLbl {
			procSetBkColor.Call(hdc, clrCanvas)
			procSetTextColor.Call(hdc, clrTextMuted)
			return winUI.brushCanvas
		}
		procSetBkColor.Call(hdc, clrCardBg)
		procSetTextColor.Call(hdc, clrTextDark)
		return winUI.brushCard
	case wmCtlColorEdit:
		procSetBkColor.Call(wParam, clrCardBg)
		procSetTextColor.Call(wParam, clrTextDark)
		return winUI.brushCard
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
			setText(winUI.statusLbl, "☁️ 正在同步正式分类目录到云端（忽略 Inbox）...")
			go func() {
				n, err := winCtrl.SyncFeishu()
				postUI(func() {
					refreshHomeWin(getText(winUI.searchEdit), "")
					if err != nil {
						msgBox("云同步失败", err.Error(), true)
					} else {
						msgBox("云同步完成", fmt.Sprintf("共同步 %d 条正式笔记", n), false)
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
