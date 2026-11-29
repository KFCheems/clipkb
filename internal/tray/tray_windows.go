//go:build windows

package tray

import (
	"context"
	"log"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"clipkb/internal/assets"
	"clipkb/internal/notify"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procLoadIconW           = user32.NewProc("LoadIconW")
	procLoadImageW          = user32.NewProc("LoadImageW")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procDestroyMenu         = user32.NewProc("DestroyMenu")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
)

const (
	wmApp           = 0x8000
	wmTrayCallback  = wmApp + 1
	wmCommand       = 0x0111
	wmClose         = 0x0010
	wmDestroy       = 0x0002
	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205
	wmNull          = 0x0000

	nimAdd    = 0x00000000
	nimModify = 0x00000001
	nimDelete = 0x00000002

	nifMessage = 0x00000001
	nifIcon    = 0x00000002
	nifTip     = 0x00000004
	nifInfo    = 0x00000010
	niifInfo   = 0x00000001

	idiApplication = 32512

	mfString    = 0x00000000
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmBottomAlign = 0x0020

	menuOpenWebUI = 1001
	menuCapture   = 1002
	menuOrganize  = 1003
	menuSyncFS    = 1004
	menuQuit      = 1005
)

type point struct {
	X, Y int32
}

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

type notifyIconDataW struct {
	CbSize           uint32
	Hwnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         [16]byte
	HBalloonIcon     uintptr
}

var (
	trayMu      sync.Mutex
	trayCB      Callbacks
	trayRegOnce sync.Once
)

// Start creates a native Windows system tray icon with a right-click context menu.
func Start(ctx context.Context, cb Callbacks) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	trayMu.Lock()
	trayCB = cb
	trayMu.Unlock()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString("ClipKBTrayWindowClass")

	trayRegOnce.Do(func() {
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(trayWndProc),
			HInstance:     hInst,
			LpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})

	winTitle, _ := syscall.UTF16PtrFromString("ClipKB")
	hwnd, _, err := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(winTitle)),
		0, 0, 0, 0, 0,
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		log.Printf("[tray/windows] 创建托盘消息窗口失败: %v", err)
		return
	}

	var hIcon uintptr
	if icoPath := assets.EnsureIconICOFile(); icoPath != "" {
		p, _ := syscall.UTF16PtrFromString(icoPath)
		hIcon, _, _ = procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), 1, 0, 0, 0x0010|0x0040)
	}
	if hIcon == 0 {
		hIcon, _, _ = procLoadIconW.Call(0, idiApplication)
	}
	nid := notifyIconDataW{
		CbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		Hwnd:             hwnd,
		UID:              1,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: wmTrayCallback,
		HIcon:            hIcon,
	}
	tip, _ := syscall.UTF16FromString("ClipKB 个人知识库 (Obsidian + 飞书)")
	copy(nid.SzTip[:], tip)

	procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	notify.RegisterWindowsHandler(func(title, body string) {
		n := notifyIconDataW{
			CbSize:      uint32(unsafe.Sizeof(notifyIconDataW{})),
			Hwnd:        hwnd,
			UID:         1,
			UFlags:      nifInfo,
			DwInfoFlags: niifInfo,
		}
		t16, _ := syscall.UTF16FromString(title)
		b16, _ := syscall.UTF16FromString(body)
		copy(n.SzInfoTitle[:], t16)
		copy(n.SzInfo[:], b16)
		procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&n)))
	})
	defer procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	log.Printf("[tray/windows] Windows 系统托盘图标与右键菜单已启动")

	go func() {
		<-ctx.Done()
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

func trayWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmTrayCallback:
		switch uint32(lParam) {
		case wmLButtonDblClk:
			invokeCB(func(c Callbacks) {
				if c.OpenWebUI != nil {
					go c.OpenWebUI()
				}
			})
		case wmRButtonUp:
			showTrayMenu(hwnd)
		}
		return 0
	case wmCommand:
		cmdID := uint32(wParam & 0xFFFF)
		switch cmdID {
		case menuOpenWebUI:
			invokeCB(func(c Callbacks) {
				if c.OpenWebUI != nil {
					go c.OpenWebUI()
				}
			})
		case menuCapture:
			invokeCB(func(c Callbacks) {
				if c.CaptureNow != nil {
					go c.CaptureNow()
				}
			})
		case menuOrganize:
			invokeCB(func(c Callbacks) {
				if c.OrganizeInbox != nil {
					go c.OrganizeInbox()
				}
			})
		case menuSyncFS:
			invokeCB(func(c Callbacks) {
				if c.SyncFeishu != nil {
					go c.SyncFeishu()
				}
			})
		case menuQuit:
			invokeCB(func(c Callbacks) {
				if c.Quit != nil {
					go c.Quit()
				}
			})
			procDestroyWindow.Call(hwnd)
		}
		return 0
	case wmClose:
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func showTrayMenu(hwnd uintptr) {
	hMenu, _, _ := procCreatePopupMenu.Call()
	if hMenu == 0 {
		return
	}
	defer procDestroyMenu.Call(hMenu)

	appendMenuItem(hMenu, mfString, menuOpenWebUI, "🪟 打开 ClipKB 主窗口")
	appendMenuItem(hMenu, mfString, menuCapture, "📥 立即抓取剪贴板入库")
	appendMenuItem(hMenu, mfString, menuOrganize, "✨ AI 整理 Inbox")
	appendMenuItem(hMenu, mfString, menuSyncFS, "☁️ 同步笔记到飞书")
	procAppendMenuW.Call(hMenu, mfSeparator, 0, 0)
	appendMenuItem(hMenu, mfString, menuQuit, "❌ 退出 ClipKB")

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	procTrackPopupMenu.Call(hMenu, tpmBottomAlign|tpmRightButton, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	procPostMessageW.Call(hwnd, wmNull, 0, 0)
}

func appendMenuItem(hMenu uintptr, flags, id uint32, label string) {
	p, _ := syscall.UTF16PtrFromString(label)
	procAppendMenuW.Call(hMenu, uintptr(flags), uintptr(id), uintptr(unsafe.Pointer(p)))
}

func invokeCB(fn func(Callbacks)) {
	trayMu.Lock()
	cb := trayCB
	trayMu.Unlock()
	fn(cb)
}
