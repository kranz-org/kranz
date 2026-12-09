package ui

import (
	"github.com/charmbracelet/bubbles/cursor"
	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

type helpPage int

const (
	helpContents helpPage = iota
	helpTopic
	helpSearch
)

type helpState struct {
	page           helpPage
	topic          int
	selection      int
	contentsOffset int
	offset         int
	searchFrom     helpPage
	searchOffset   int
	input          textinput.Model
}

func (m *Model) openHelp() {
	m.help = helpState{}
	m.showHelpContents()
	m.mode = ModeHelp
}

func (m *Model) showHelpTopic(index int) {
	m.help.page, m.help.topic, m.help.selection, m.help.offset = helpTopic, index, index, 0
	m.help.input.Blur()
}

func (m *Model) newHelpSearchInput() textinput.Model {
	input := textinput.New()
	input.Prompt = "Search "
	input.Placeholder = "Keys, commands or sections"
	input.Width = max(1, m.helpWidth()-len(input.Prompt)-1)
	input.Cursor.SetMode(cursor.CursorStatic)
	input.Focus()
	return input
}

func (m *Model) showHelpContents() {
	m.help.page = helpContents
	m.help.input = m.newHelpSearchInput()
}

func (m *Model) openHelpSearch() {
	m.help.searchFrom, m.help.searchOffset = m.help.page, m.help.offset
	m.help.page, m.help.offset = helpSearch, 0
	m.help.input = m.newHelpSearchInput()
}

func (m *Model) updateHelpSearch(msg tea.Msg) tea.Cmd {
	state := &m.help
	input := &state.input
	before := input.Value()
	input.Width = max(1, m.helpWidth()-len(input.Prompt)-1)
	var cmd tea.Cmd
	*input, cmd = input.Update(msg)
	if input.Value() == before {
		return cmd
	}
	state.offset = 0
	if state.page == helpContents && input.Value() != "" {
		state.page, state.searchFrom, state.searchOffset = helpSearch, helpContents, 0
	} else if state.page == helpSearch && state.searchFrom == helpContents && input.Value() == "" {
		m.showHelpContents()
	}
	return cmd
}

func (m *Model) scrollHelp(step int) {
	state := &m.help
	if state.page == helpContents {
		state.selection = max(0, min(len(helpSections())-1, state.selection+step))
		state.contentsOffset = min(max(state.contentsOffset, state.selection-m.helpVisibleBodyHeight()+1), state.selection)
		return
	}
	state.offset = max(0, min(m.maxHelpOffset(), state.offset+step))
}

func (m *Model) handleHelpKeys(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	state := &m.help
	switch msg.Type {
	case tea.KeyEsc:
		switch state.page {
		case helpContents:
			m.mode = ModeNormal
		case helpTopic:
			m.showHelpContents()
		case helpSearch:
			if state.searchFrom == helpContents {
				m.showHelpContents()
			} else {
				state.input.Blur()
				state.page, state.offset = helpTopic, state.searchOffset
			}
		}
		return m, nil
	case tea.KeyTab, tea.KeyShiftTab:
		m.showHelpContents()
		return m, nil
	case tea.KeyUp:
		m.scrollHelp(-1)
		return m, nil
	case tea.KeyDown:
		m.scrollHelp(1)
		return m, nil
	case tea.KeyPgUp:
		m.scrollHelp(-m.helpVisibleBodyHeight())
		return m, nil
	case tea.KeyPgDown:
		m.scrollHelp(m.helpVisibleBodyHeight())
		return m, nil
	case tea.KeyEnter:
		if state.page == helpContents {
			m.showHelpTopic(state.selection)
			return m, nil
		}
	}
	if state.page != helpTopic {
		return m, m.updateHelpSearch(msg)
	}
	switch {
	case msg.String() == "/":
		m.openHelpSearch()
	case key.Matches(msg, m.keys.Up):
		m.scrollHelp(-1)
	case key.Matches(msg, m.keys.Down):
		m.scrollHelp(1)
	case msg.String() == "q", msg.String() == "?":
		m.mode = ModeNormal
	}
	return m, nil
}
