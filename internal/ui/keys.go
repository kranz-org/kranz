package ui

import (
	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
)

// KeyMap defines every keyboard shortcut used by the application.
type KeyMap struct {
	LogTool                 key.Binding
	Up                      key.Binding
	Down                    key.Binding
	Left                    key.Binding
	Right                   key.Binding
	Open                    key.Binding
	Select                  key.Binding
	Toggle                  key.Binding
	ForceStart              key.Binding
	FocusList               key.Binding
	FocusDetails            key.Binding
	FocusLogs               key.Binding
	NextPanel               key.Binding
	PreviousPanel           key.Binding
	PinLogs                 key.Binding
	Reload                  key.Binding
	Shell                   key.Binding
	Quit                    key.Binding
	StartAll                key.Binding
	SelectDeps              key.Binding
	SelectDependents        key.Binding
	ExpandDeps              key.Binding
	ExpandDependents        key.Binding
	ResourceWindowPrevious  key.Binding
	ResourceRefreshPrevious key.Binding
	StopAll                 key.Binding
	Restart                 key.Binding
	ForceRestart            key.Binding
	RestartAll              key.Binding
	Tags                    key.Binding
	ResetTags               key.Binding
	Health                  key.Binding
	Notifs                  key.Binding
	Search                  key.Binding
	WrapLogs                key.Binding
	LogTime                 key.Binding
	Freeze                  key.Binding
	Clear                   key.Binding
	Disable                 key.Binding
	Help                    key.Binding
	ConfigMap               key.Binding
	Dependencies            key.Binding
	Topology                key.Binding
	Resources               key.Binding
	ServiceUsage            key.Binding
	ClearSearch             key.Binding
	Kill                    key.Binding
	Skip                    key.Binding
	Cancel                  key.Binding
	Yes                     key.Binding
	No                      key.Binding
	Runtimes                key.Binding
}

// DefaultKeyMap returns Kranz's standard keyboard bindings.
func DefaultKeyMap() KeyMap {
	return KeyMap{
		LogTool: key.NewBinding(key.WithKeys("ctrl+g"), key.WithHelp("Ctrl+G", "toggle log processing / open viewer")),
		Up: key.NewBinding(
			key.WithKeys("up", "k"),
			key.WithHelp("↑/k", "up"),
		),
		Down: key.NewBinding(
			key.WithKeys("down", "j"),
			key.WithHelp("↓/j", "down"),
		),
		Left: key.NewBinding(
			key.WithKeys("left"),
			key.WithHelp("←", "previous list"),
		),
		Right: key.NewBinding(
			key.WithKeys("right"),
			key.WithHelp("→", "next list"),
		),
		Open: key.NewBinding(
			key.WithKeys("enter"),
			key.WithHelp("enter", "expand/collapse"),
		),
		Select: key.NewBinding(
			key.WithKeys(" "),
			key.WithHelp("space", "select service"),
		),
		Toggle: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", "start/stop or run action"),
		),
		ForceStart: key.NewBinding(
			key.WithKeys("S", "shift+s"),
			key.WithHelp("Shift+S", "start/stop without dependencies"),
		),
		FocusList: key.NewBinding(
			key.WithKeys("1"),
			key.WithHelp("1", "focus services/tags"),
		),
		FocusDetails: key.NewBinding(
			key.WithKeys("2"),
			key.WithHelp("2", "focus details"),
		),
		FocusLogs: key.NewBinding(
			key.WithKeys("3"),
			key.WithHelp("3", "focus logs"),
		),
		NextPanel: key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "next panel"),
		),
		PreviousPanel: key.NewBinding(
			key.WithKeys("shift+tab"),
			key.WithHelp("shift+tab", "previous panel"),
		),
		PinLogs: key.NewBinding(
			key.WithKeys("#", "shift+3"),
			key.WithHelp("Shift+3", "pin current/unpin existing"),
		),
		Reload: key.NewBinding(
			key.WithKeys("ctrl+l"),
			key.WithHelp("Ctrl+L", "reload config and appearance"),
		),
		Shell: key.NewBinding(
			key.WithKeys("ctrl+o"),
			key.WithHelp("Ctrl+O", "open/close command shell"),
		),
		Quit: key.NewBinding(
			key.WithKeys("q", "ctrl+c"),
			key.WithHelp("q", "quit"),
		),
		StartAll: key.NewBinding(
			key.WithKeys("a"),
			key.WithHelp("a", "select/clear all"),
		),
		SelectDeps: key.NewBinding(
			key.WithKeys("A", "shift+a"),
			key.WithHelp("Shift+A", "toggle service and dependencies"),
		),
		SelectDependents: key.NewBinding(
			key.WithKeys("D", "shift+d"),
			key.WithHelp("Shift+D", "select service and dependents"),
		),
		ExpandDeps: key.NewBinding(
			key.WithKeys("Q", "shift+q"),
			key.WithHelp("Shift+Q", "add dependencies to selection"),
		),
		ExpandDependents: key.NewBinding(
			key.WithKeys("E", "shift+e"),
			key.WithHelp("Shift+E", "add dependents to selection"),
		),
		ResourceWindowPrevious:  key.NewBinding(key.WithKeys("W", "shift+w")),
		ResourceRefreshPrevious: key.NewBinding(key.WithKeys("R", "shift+r")),
		StopAll: key.NewBinding(
			key.WithKeys("ctrl+a"),
			key.WithHelp("Ctrl+A", "stop all"),
		),
		Restart: key.NewBinding(
			key.WithKeys("r"),
			key.WithHelp("r", "start/restart focused service"),
		),
		ForceRestart: key.NewBinding(
			key.WithKeys("R", "shift+r"),
			key.WithHelp("Shift+R", "restart without dependencies"),
		),
		RestartAll: key.NewBinding(
			key.WithKeys("ctrl+r"),
			key.WithHelp("Ctrl+R", "restart running services"),
		),
		Tags: key.NewBinding(
			key.WithKeys("t"),
			key.WithHelp("t", "services/tags"),
		),
		ResetTags: key.NewBinding(
			key.WithKeys("T", "shift+t"),
			key.WithHelp("Shift+T", "clear tag selection"),
		),
		Health: key.NewBinding(
			key.WithKeys("h"),
			key.WithHelp("h", "health history"),
		),
		Notifs: key.NewBinding(
			key.WithKeys("n"),
			key.WithHelp("n", "notifications"),
		),
		Search: key.NewBinding(
			key.WithKeys("/"),
			key.WithHelp("/", "search logs"),
		),
		WrapLogs: key.NewBinding(
			key.WithKeys("w"),
			key.WithHelp("w", "wrap log lines"),
		),
		LogTime: key.NewBinding(
			key.WithKeys("i"),
			key.WithHelp("i", "show/hide log timestamps"),
		),
		Freeze: key.NewBinding(
			key.WithKeys("f"),
			key.WithHelp("f", "pause/resume logs"),
		),
		Clear: key.NewBinding(
			key.WithKeys("c"),
			key.WithHelp("c", "clear logs"),
		),
		Disable: key.NewBinding(
			key.WithKeys("d"),
			key.WithHelp("d", "disable parameter"),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "help"),
		),
		ConfigMap: key.NewBinding(
			key.WithKeys("m"),
			key.WithHelp("m", "configuration map"),
		),
		Resources:    key.NewBinding(key.WithKeys("ctrl+p"), key.WithHelp("Ctrl+P", "resource monitor")),
		ServiceUsage: key.NewBinding(key.WithKeys("P"), key.WithHelp("Shift+P", "focused service resources")),
		Topology: key.NewBinding(
			key.WithKeys("g"),
			key.WithHelp("g", "project topology"),
		),
		Dependencies: key.NewBinding(
			key.WithKeys("G", "shift+g"),
			key.WithHelp("Shift+G", "dependency graph and operation plan"),
		),
		ClearSearch: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "clear log filter"),
		),
		Kill: key.NewBinding(
			key.WithKeys("k"),
			key.WithHelp("k", "kill process"),
		),
		Skip: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", "skip"),
		),
		Cancel: key.NewBinding(
			key.WithKeys("c", "esc"),
			key.WithHelp("c", "cancel"),
		),
		Yes: key.NewBinding(
			key.WithKeys("y"),
			key.WithHelp("y", "yes"),
		),
		No: key.NewBinding(
			key.WithKeys("n", "esc"),
			key.WithHelp("n", "no"),
		),
		Runtimes: key.NewBinding(
			key.WithKeys("p"),
			key.WithHelp("p", "switch runtime"),
		),
	}
}

const (
	russianShortcutRunes = "ёйцукенгшщзхъфывапролджэячсмитьбюЁЙЦУКЕНГШЩЗХЪФЫВАПРОЛДЖЭЯЧСМИТЬБЮ"
	latinShortcutRunes   = "`qwertyuiop[]asdfghjkl;'zxcvbnm,.~QWERTYUIOP{}ASDFGHJKL:\"ZXCVBNM<>"
)

// normalizeShortcutKey maps standard Russian JCUKEN input back to the Latin
// key printed in Kranz's shortcuts. Traditional terminal input contains the
// resulting rune, not a physical key code, so layout normalization must be an
// explicit table. Paste and multi-rune IME input are deliberately untouched.
func normalizeShortcutKey(msg tea.KeyMsg) tea.KeyMsg {
	if msg.Type != tea.KeyRunes || msg.Paste || len(msg.Runes) != 1 {
		return msg
	}
	r := msg.Runes[0]
	for index, candidate := range []rune(russianShortcutRunes) {
		if candidate == r {
			msg.Runes = []rune{[]rune(latinShortcutRunes)[index]}
			return msg
		}
	}
	// On JCUKEN the physical / and Shift+/ keys produce . and ,. Neither is a
	// Kranz shortcut in the Latin layout, so these are safe aliases for / and ?.
	switch r {
	case '.':
		msg.Runes = []rune{'/'}
	case ',':
		msg.Runes = []rune{'?'}
	}
	return msg
}
