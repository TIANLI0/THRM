//go:build !windows

package notifier

func (m *Manager) TrayError(title, message string) {
	m.Notify(title, message)
}
