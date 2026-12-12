package notifier

import "golang.org/x/sys/windows"

// TrayError runs on the tray action worker, not the menu's event loop.
// A direct response to a click must remain visible when toasts are muted.
func (m *Manager) TrayError(title, message string) {
	text, textErr := windows.UTF16PtrFromString(message)
	caption, titleErr := windows.UTF16PtrFromString(title)
	if textErr == nil && titleErr == nil {
		if result, _ := windows.MessageBox(0, text, caption, windows.MB_OK|windows.MB_ICONWARNING|windows.MB_SETFOREGROUND); result != 0 {
			return
		}
	}
	m.Notify(title, message)
}
