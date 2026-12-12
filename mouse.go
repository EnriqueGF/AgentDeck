package main

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// Screen layout the click handler relies on (must match View):
//   y=0 header, y=1 rule, body from y=2 (panel border), y=3 panel title,
//   list rows from y=4; footer is the last 3 lines (rule, hints, toast).
const (
	bodyTop      = 2
	listTop      = bodyTop + 2
	doubleClick  = 450 * time.Millisecond
	footerLines  = 3
	headerLines  = 2
)

func keyMsg(k string) tea.KeyMsg {
	switch k {
	case "enter":
		return tea.KeyMsg{Type: tea.KeyEnter}
	case "esc":
		return tea.KeyMsg{Type: tea.KeyEsc}
	case "right":
		return tea.KeyMsg{Type: tea.KeyRight}
	case "left":
		return tea.KeyMsg{Type: tea.KeyLeft}
	}
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
}

func hitAt(hits []hit, x int) string {
	for _, h := range hits {
		if x >= h.x0 && x < h.x1 {
			return h.key
		}
	}
	return ""
}

func (m model) click(x, y int) (tea.Model, tea.Cmd) {
	if m.modal != mNone {
		return m.clickModal(x, y)
	}
	bodyH := m.h - headerLines - footerLines

	// Leaving the search box on any click outside it, so keys are not typed into it.
	if m.filtering && !(m.tab == tSessions && y == listTop && x < m.leftWidth()) {
		m.filtering = false
		m.filter.Blur()
	}

	switch {
	case y == 0:
		if k := hitAt(segmentHits(m.headerSegments()), x); k != "" {
			return m.Update(keyMsg(k))
		}
		return m, nil
	case y == m.h-2:
		if k := hitAt(segmentHits(m.footerSegments()), x); k != "" {
			return m.Update(keyMsg(k))
		}
		return m, nil
	case m.tab == tWindows && x >= m.leftWidth() && y > bodyTop && y < bodyTop+bodyH-1:
		return m.clickWindowPanel(x, y)
	case y < listTop || y >= bodyTop+bodyH-1 || x >= m.leftWidth():
		return m, nil
	}

	idx := -1
	switch m.tab {
	case tLaunch, tAccounts, tWindows:
		var rows []listRow
		var sel int
		switch m.tab {
		case tLaunch:
			rows, sel = m.launchRows()
		case tAccounts:
			rows, sel = m.accountRows()
		default:
			rows, sel = m.windowRows()
		}
		a, b := window(len(rows), sel, bodyH-3)
		if r := a + (y - listTop); r >= a && r < b {
			idx = rows[r].idx
		}
	case tSessions:
		switch {
		case y == listTop:
			m.filtering = true
			m.filter.Focus()
			return m, nil
		case y == listTop+1:
			return m.Update(keyMsg("t")) // the "todas · N sesiones" line cycles the tool filter
		}
		rowsH := (bodyH - 5) / 2
		a, b := window(len(m.shown), m.sIdx, rowsH)
		if r := a + (y-listTop-2)/2; y >= listTop+2 && r < b {
			idx = r
		}
	}
	if idx < 0 {
		return m, nil
	}

	now := time.Now()
	double := m.lastClickTab == m.tab && m.lastClickIdx == idx && now.Sub(m.lastClickAt) < doubleClick
	m.lastClickTab, m.lastClickIdx, m.lastClickAt = m.tab, idx, now
	switch m.tab {
	case tLaunch:
		m.lIdx = idx
	case tSessions:
		m.sIdx = idx
	case tAccounts:
		m.aIdx = idx
	case tWindows:
		m.wIdx = idx
	}
	if double {
		m.lastClickAt = time.Time{}
		return m.Update(keyMsg("enter"))
	}
	return m, nil
}

func (m model) clickModal(x, y int) (tea.Model, tea.Cmd) {
	box := m.overlayBox()
	bw, bh := lipgloss.Width(box), lipgloss.Height(box)
	left, top := (m.w-bw)/2, (m.h-bh)/2
	inside := x >= left && x < left+bw && y >= top && y < top+bh
	switch m.modal {
	case mHelp:
		m.modal = mNone
		return m, nil
	case mConfirmDelete, mConfirmClose:
		if !inside {
			m.modal = mNone
		}
		return m, nil
	}
	if !inside {
		return m.Update(keyMsg("esc"))
	}
	if m.modal == mDir {
		// border, title, blank, input, blank, hint → suggestions start at row 6
		if i := y - top - 6; i >= 0 && i < len(m.suggest) {
			m.sugIdx = i
			return m.Update(keyMsg("enter"))
		}
	}
	return m, nil
}
