package tray

// Callbacks defines actions triggered from the system tray menu.
type Callbacks struct {
	OpenWebUI     func()
	CaptureNow    func()
	OrganizeInbox func()
	SyncFeishu    func()
	Quit          func()
}
