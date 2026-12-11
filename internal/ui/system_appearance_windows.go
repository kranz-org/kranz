package ui

import "golang.org/x/sys/windows/registry"

func detectSystemDarkMode() (dark, available bool) {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Themes\Personalize`, registry.QUERY_VALUE)
	if err != nil {
		return false, false
	}
	defer key.Close()
	value, kind, err := key.GetIntegerValue("AppsUseLightTheme")
	if err != nil || kind != registry.DWORD {
		return false, false
	}
	return value == 0, true
}
