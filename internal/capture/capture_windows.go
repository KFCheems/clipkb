//go:build windows

package capture

import (
	"context"
	"fmt"
	"log"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")

	procGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procGetWindowTextW      = user32.NewProc("GetWindowTextW")
	procGetWindowRect       = user32.NewProc("GetWindowRect")
	procSetWindowRgn        = user32.NewProc("SetWindowRgn")
	procSetLayeredAttrs     = user32.NewProc("SetLayeredWindowAttributes")
	procLoadImageW          = user32.NewProc("LoadImageW")
	procDrawIconEx          = user32.NewProc("DrawIconEx")
	procDestroyIcon         = user32.NewProc("DestroyIcon")
	procKeybdEvent          = user32.NewProc("keybd_event")
	procOpenClipboard       = user32.NewProc("OpenClipboard")
	procCloseClipboard      = user32.NewProc("CloseClipboard")
	procGetClipboardData    = user32.NewProc("GetClipboardData")
	procRegisterHotKey      = user32.NewProc("RegisterHotKey")
	procUnregisterHotKey    = user32.NewProc("UnregisterHotKey")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procPeekMessageW        = user32.NewProc("PeekMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procSetTimer            = user32.NewProc("SetTimer")
	procKillTimer           = user32.NewProc("KillTimer")
	procBeginPaint          = user32.NewProc("BeginPaint")
	procEndPaint            = user32.NewProc("EndPaint")
	procFillRect            = user32.NewProc("FillRect")
	procDrawTextW           = user32.NewProc("DrawTextW")
	procSetBkMode           = gdi32.NewProc("SetBkMode")
	procSetTextColor        = gdi32.NewProc("SetTextColor")
	procCreateSolidBrush    = gdi32.NewProc("CreateSolidBrush")
	procDeleteObject        = gdi32.NewProc("DeleteObject")
	procCreateFontW         = gdi32.NewProc("CreateFontW")
	procSelectObject        = gdi32.NewProc("SelectObject")
	procCreateEllipticRgn   = gdi32.NewProc("CreateEllipticRgn")
	procEllipse             = gdi32.NewProc("Ellipse")
	procCreatePen           = gdi32.NewProc("CreatePen")
	procRoundRect           = gdi32.NewProc("RoundRect")
	procGetDpiForSystem     = user32.NewProc("GetDpiForSystem")
	procGlobalLock          = kernel32.NewProc("GlobalLock")
	procGlobalUnlock        = kernel32.NewProc("GlobalUnlock")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procLstrlenW            = kernel32.NewProc("lstrlenW")
	procRtlMoveMemory       = kernel32.NewProc("RtlMoveMemory")
)

const (
	vkLButton       = 0x01
	vkControl       = 0x11
	vkC             = 0x43
	keyEventKeyUp   = 0x0002
	cfUnicodeText   = 13
	wmHotkey        = 0x0312
	wmPaint         = 0x000F
	wmLButtonDown   = 0x0201
	wmTimer         = 0x0113
	wmDestroy       = 0x0002
	modAlt          = 0x0001
	modControl      = 0x0002
	modShift        = 0x0004
	wsPopup         = 0x80000000
	wsBorder        = 0x00800000
	wsExTopmost     = 0x00000008
	wsExToolWindow  = 0x00000080
	wsExNoActivate  = 0x08000000
	wsExLayered     = 0x00080000
	lwaAlpha        = 0x00000002
	swShowNoActive  = 4
	dtCenter        = 0x00000001
	dtVCenter       = 0x00000004
	dtSingleLine    = 0x00000020
	transparentBk   = 1
	popupTimerID    = 1001
	watchTimerID    = 1002
	vkRButton       = 0x02
	vkEscape        = 0x1B
	hotkeyID        = 1
)

type point struct {
	X, Y int32
}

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

type paintStruct struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     rect
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

// CaptureOnce reads the current Windows Unicode clipboard text and active window title.
func CaptureOnce() (string, string, error) {
	text, err := readClipboardText()
	if err != nil {
		return "", "", err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", "", fmt.Errorf("剪贴板为空，请先选中或复制文本")
	}
	return text, activeWindowTitle(), nil
}

// StartWatcher runs both the Windows global hotkey listener and mouse drag-select floating popup.
func StartWatcher(ctx context.Context, opts Options, onSave SaveFunc) error {
	var wg sync.WaitGroup

	if opts.Mode == "hotkey" || opts.Mode == "both" || opts.Mode == "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runHotkeyLoop(ctx, opts.Hotkey, onSave)
		}()
	}

	if opts.Mode == "popup" || opts.Mode == "both" || opts.Mode == "" {
		wg.Add(1)
		go func() {
			defer wg.Done()
			runMouseSelectionLoop(ctx, opts, onSave)
		}()
	}

	<-ctx.Done()
	return nil
}

func runHotkeyLoop(ctx context.Context, hotkeySpec string, onSave SaveFunc) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	mods, vk := parseWindowsHotkey(hotkeySpec)
	r, _, err := procRegisterHotKey.Call(0, hotkeyID, uintptr(mods), uintptr(vk))
	if r == 0 {
		log.Printf("[capture/windows] 注册全局快捷键 %s 失败: %v", hotkeySpec, err)
		return
	}
	defer procUnregisterHotKey.Call(0, hotkeyID)
	log.Printf("[capture/windows] 全局快捷键已就绪: %s（选中文本后按下即存入知识库 Inbox）", hotkeySpec)

	var m msg
	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		ret, _, _ := procPeekMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0, 1)
		if ret == 0 {
			time.Sleep(40 * time.Millisecond)
			continue
		}
		if m.Message == wmHotkey && m.WParam == hotkeyID {
			triggerCopy()
			time.Sleep(80 * time.Millisecond)
			if text, err := readClipboardText(); err == nil && strings.TrimSpace(text) != "" {
				if err := onSave(strings.TrimSpace(text), activeWindowTitle()); err != nil {
					log.Printf("[capture/windows] 保存失败: %v", err)
				}
			}
		}
	}
}

func runMouseSelectionLoop(ctx context.Context, opts Options, onSave SaveFunc) {
	minLen := opts.MinTextLen
	if minLen <= 0 {
		minLen = 2
	}
	timeout := time.Duration(opts.PopupTimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 5 * time.Second
	}

	log.Printf("[capture/windows] 鼠标划词监听已启动（拖动选词释放后弹出悬浮按钮“+ 知识库”）")

	var (
		dragging   bool
		downPt     point
		lastClip, _ = readClipboardText()
	)

	ticker := time.NewTicker(30 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			state, _, _ := procGetAsyncKeyState.Call(vkLButton)
			isDown := (state & 0x8000) != 0

			if isDown && !dragging {
				dragging = true
				procGetCursorPos.Call(uintptr(unsafe.Pointer(&downPt)))
			} else if !isDown && dragging {
				dragging = false
				var upPt point
				procGetCursorPos.Call(uintptr(unsafe.Pointer(&upPt)))
				dx := upPt.X - downPt.X
				dy := upPt.Y - downPt.Y
				if dx < 0 {
					dx = -dx
				}
				if dy < 0 {
					dy = -dy
				}
				if dx < 12 && dy < 12 {
					continue
				}

				// Wait briefly for target app to finalize selection, then send Ctrl+C.
				time.Sleep(50 * time.Millisecond)
				triggerCopy()
				time.Sleep(80 * time.Millisecond)

				curClip, err := readClipboardText()
				if err != nil {
					continue
				}
				curClip = strings.TrimSpace(curClip)
				if curClip == "" || curClip == strings.TrimSpace(lastClip) || len([]rune(curClip)) < minLen {
					continue
				}
				lastClip = curClip
				src := activeWindowTitle()

				go func(x, y int32, text, source string) {
					if showFloatingAddButton(x+14, y+18, timeout) {
						if err := onSave(text, source); err != nil {
							log.Printf("[capture/windows] 保存失败: %v", err)
						}
					}
				}(upPt.X, upPt.Y, curClip, src)
			}
		}
	}
}

var (
	popupRegOnce sync.Once
	popupClass   = "ClipKBFloatingAddBtn"
	popupStateMu sync.Mutex
	popupClicked = make(map[uintptr]bool)
)

func showFloatingAddButton(x, y int32, timeout time.Duration) bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInst, _, _ := procGetModuleHandleW.Call(0)
	className, _ := syscall.UTF16PtrFromString(popupClass)

	popupRegOnce.Do(func() {
		wc := wndClassExW{
			CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
			LpfnWndProc:   syscall.NewCallback(floatingWndProc),
			HInstance:     hInst,
			LpszClassName: className,
		}
		procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	})

	title, _ := syscall.UTF16PtrFromString("+ 知识库")
	hwnd, _, _ := procCreateWindowExW.Call(
		wsExTopmost|wsExToolWindow|wsExNoActivate|wsExLayered,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		wsPopup,
		uintptr(x), uintptr(y),
		uintptr(pillScale(30)), uintptr(pillScale(30)),
		0, 0, hInst, 0,
	)
	if hwnd == 0 {
		return false
	}

	popupStateMu.Lock()
	popupClicked[hwnd] = false
	popupStateMu.Unlock()

	sz := pillScale(30)
	rgn, _, _ := procCreateEllipticRgn.Call(0, 0, uintptr(sz+1), uintptr(sz+1))
	if rgn != 0 {
		procSetWindowRgn.Call(hwnd, rgn, 1)
	}
	procSetLayeredAttrs.Call(hwnd, 0, 210, lwaAlpha) // ~88% translucent glass look
	procSetTimer.Call(hwnd, popupTimerID, uintptr(timeout.Milliseconds()), 0)
	procSetTimer.Call(hwnd, watchTimerID, 40, 0)
	procShowWindow.Call(hwnd, swShowNoActive)

	var m msg
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}

	popupStateMu.Lock()
	clicked := popupClicked[hwnd]
	delete(popupClicked, hwnd)
	popupStateMu.Unlock()
	return clicked
}

func floatingWndProc(hwnd uintptr, uMsg uint32, wParam, lParam uintptr) uintptr {
	switch uMsg {
	case wmPaint:
		var ps paintStruct
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		sz := pillScale(30)
		// Sleek dark-glass circle with crisp white rim
		brush, _, _ := procCreateSolidBrush.Call(0x00523B2B) // BGR frosted slate-indigo
		pen, _, _ := procCreatePen.Call(0, 1, 0x00E8E8FF)
		oldB, _, _ := procSelectObject.Call(hdc, brush)
		oldP, _, _ := procSelectObject.Call(hdc, pen)
		procEllipse.Call(hdc, 0, 0, uintptr(sz), uintptr(sz))
		procSelectObject.Call(hdc, oldB)
		procSelectObject.Call(hdc, oldP)
		procDeleteObject.Call(brush)
		procDeleteObject.Call(pen)

		procSetBkMode.Call(hdc, transparentBk)
		procSetTextColor.Call(hdc, 0x00FFFFFF)
		fontName, _ := syscall.UTF16PtrFromString("Segoe UI Symbol")
		fh := -pillScale(16)
		hFont, _, _ := procCreateFontW.Call(uintptr(uint32(fh)), 0, 0, 0, 600, 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(fontName)))
		var oldFont uintptr
		if hFont != 0 {
			oldFont, _, _ = procSelectObject.Call(hdc, hFont)
		}
		sym, _ := syscall.UTF16FromString("✦")
		rc := rect{0, 0, sz, sz}
		procDrawTextW.Call(hdc, uintptr(unsafe.Pointer(&sym[0])), uintptr(len(sym)-1), uintptr(unsafe.Pointer(&rc)), dtCenter|dtVCenter|dtSingleLine)
		if hFont != 0 {
			procSelectObject.Call(hdc, oldFont)
			procDeleteObject.Call(hFont)
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmLButtonDown:
		popupStateMu.Lock()
		popupClicked[hwnd] = true
		popupStateMu.Unlock()
		procKillTimer.Call(hwnd, popupTimerID)
		procDestroyWindow.Call(hwnd)
		return 0
	case wmTimer:
		if wParam == watchTimerID {
			// Dismiss immediately on Escape or mouse click outside the tiny pill (selection cancelled)
			esc, _, _ := procGetAsyncKeyState.Call(vkEscape)
			if (esc & 0x8000) != 0 {
				procKillTimer.Call(hwnd, popupTimerID)
				procKillTimer.Call(hwnd, watchTimerID)
				procDestroyWindow.Call(hwnd)
				return 0
			}
			lbtn, _, _ := procGetAsyncKeyState.Call(vkLButton)
			rbtn, _, _ := procGetAsyncKeyState.Call(vkRButton)
			if (lbtn&0x8000) != 0 || (rbtn&0x8000) != 0 {
				var pt point
				var wr rect
				procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
				procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&wr)))
				if pt.X < wr.Left || pt.X > wr.Right || pt.Y < wr.Top || pt.Y > wr.Bottom {
					procKillTimer.Call(hwnd, popupTimerID)
					procKillTimer.Call(hwnd, watchTimerID)
					procDestroyWindow.Call(hwnd)
				}
			}
			return 0
		}
		procKillTimer.Call(hwnd, popupTimerID)
		procKillTimer.Call(hwnd, watchTimerID)
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(uMsg), wParam, lParam)
	return ret
}

func triggerCopy() {
	procKeybdEvent.Call(vkControl, 0, 0, 0)
	procKeybdEvent.Call(vkC, 0, 0, 0)
	time.Sleep(15 * time.Millisecond)
	procKeybdEvent.Call(vkC, 0, keyEventKeyUp, 0)
	procKeybdEvent.Call(vkControl, 0, keyEventKeyUp, 0)
}

func readClipboardText() (string, error) {
	r, _, err := procOpenClipboard.Call(0)
	if r == 0 {
		return "", fmt.Errorf("OpenClipboard failed: %v", err)
	}
	defer procCloseClipboard.Call()

	h, _, _ := procGetClipboardData.Call(cfUnicodeText)
	if h == 0 {
		return "", nil
	}
	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		return "", nil
	}
	defer procGlobalUnlock.Call(h)

	n, _, _ := procLstrlenW.Call(ptr)
	if n == 0 {
		return "", nil
	}
	if n > 1<<20 {
		n = 1 << 20
	}
	buf := make([]uint16, n)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&buf[0])), ptr, n*2)
	return syscall.UTF16ToString(buf), nil
}

func activeWindowTitle() string {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return "Windows Desktop"
	}
	buf := make([]uint16, 256)
	n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
	if n == 0 {
		return "Windows Desktop"
	}
	return "Windows - " + syscall.UTF16ToString(buf[:n])
}

func parseWindowsHotkey(spec string) (uint32, uint32) {
	var mods uint32
	var vk uint32 = 'K'
	for _, part := range strings.Split(strings.ToUpper(spec), "+") {
		p := strings.TrimSpace(part)
		switch p {
		case "ALT":
			mods |= modAlt
		case "CTRL", "CONTROL":
			mods |= modControl
		case "SHIFT":
			mods |= modShift
		default:
			if len(p) == 1 && p[0] >= 'A' && p[0] <= 'Z' {
				vk = uint32(p[0])
			}
		}
	}
	if mods == 0 {
		mods = modAlt | modShift
	}
	return mods, vk
}

func pillScale(px int32) int32 {
	var dpi int32 = 96
	if procGetDpiForSystem.Find() == nil {
		if d, _, _ := procGetDpiForSystem.Call(); d >= 96 {
			dpi = int32(d)
		}
	}
	return (px*dpi + 48) / 96
}
