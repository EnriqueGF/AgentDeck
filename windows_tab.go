package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ---------------------------------------------------------------- launch records

// LaunchRecord remembers what each terminal title runs, so the window list can
// show the agent, account and folder behind a title.
type LaunchRecord struct {
	Title   string    `json:"title"`
	Tool    string    `json:"tool"`
	Account string    `json:"account"`
	Cwd     string    `json:"cwd"`
	At      time.Time `json:"at"`
}

func launchesPath() string { return filepath.Join(deckDir(), "launches.json") }

func loadLaunches() map[string]LaunchRecord {
	out := map[string]LaunchRecord{}
	var list []LaunchRecord
	if b, err := os.ReadFile(launchesPath()); err == nil && json.Unmarshal(b, &list) == nil {
		for _, r := range list {
			out[r.Title] = r
		}
	}
	return out
}

func saveLaunches(m map[string]LaunchRecord) {
	list := make([]LaunchRecord, 0, len(m))
	for _, r := range m {
		list = append(list, r)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At.After(list[j].At) })
	if len(list) > 200 {
		list = list[:200]
	}
	if b, err := json.MarshalIndent(list, "", "  "); err == nil {
		_ = os.WriteFile(launchesPath(), b, 0o644)
	}
}

// ---------------------------------------------------------------- messages

type winsMsg []Win
type winTickMsg struct{}

func winTick() tea.Cmd {
	return tea.Tick(1500*time.Millisecond, func(time.Time) tea.Msg { return winTickMsg{} })
}

func listWinsCmd() tea.Cmd { return func() tea.Msg { return winsMsg(listWindows()) } }

// setWins keeps the selection on the same window across refreshes.
func (m *model) setWins(ws []Win) {
	var keep uintptr
	if w := m.curWin(); w != nil {
		keep = w.HWND
	}
	for i := range ws {
		if ws[i].Title == "AgentDeck" {
			ws[i].Self = true
		}
	}
	rank := func(w Win) int {
		switch {
		case w.Ours:
			return 0
		case w.Self:
			return 2
		}
		return 1
	}
	sort.SliceStable(ws, func(i, j int) bool {
		if rank(ws[i]) != rank(ws[j]) {
			return rank(ws[i]) < rank(ws[j])
		}
		return strings.ToLower(ws[i].Title) < strings.ToLower(ws[j].Title)
	})
	m.wins = ws
	m.wIdx = clamp(m.wIdx, 0, len(ws)-1)
	for i, w := range ws {
		if w.HWND == keep {
			m.wIdx = i
		}
	}
}

func (m model) curWin() *Win {
	if m.wIdx < 0 || m.wIdx >= len(m.wins) {
		return nil
	}
	return &m.wins[m.wIdx]
}

func (m model) oursHWNDs() []uintptr {
	var hs []uintptr
	for _, w := range m.wins {
		if w.Ours {
			hs = append(hs, w.HWND)
		}
	}
	return hs
}

// ---------------------------------------------------------------- actions

func (m *model) winAction(a string) tea.Cmd {
	refresh := tea.Tick(150*time.Millisecond, func(time.Time) tea.Msg { return winsMsg(listWindows()) })
	switch a {
	case "tile", "cascade", "minall":
		hs := m.oursHWNDs()
		if len(hs) == 0 {
			return m.say("no hay ventanas abiertas por AgentDeck", true)
		}
		switch a {
		case "tile":
			tile(hs)
		case "cascade":
			cascade(hs)
		default:
			for _, h := range hs {
				minimizeWindow(h)
			}
		}
		return tea.Batch(refresh, m.say(fmt.Sprintf("%d ventanas colocadas", len(hs)), false))
	}
	w := m.curWin()
	if w == nil {
		return nil
	}
	var err error
	switch a {
	case "focus":
		focusWindow(w.HWND)
	case "close":
		if w.Self {
			return m.say("esa es la ventana de AgentDeck; sal con q", true)
		}
		m.closeHWND, m.closeTitle = w.HWND, w.Title
		m.modal = mConfirmClose
		return nil
	case "min":
		minimizeWindow(w.HWND)
	case "max":
		toggleMaximize(w.HWND)
	case "mv-l":
		err = nudge(w.HWND, -1, 0, 0, 0)
	case "mv-r":
		err = nudge(w.HWND, 1, 0, 0, 0)
	case "mv-u":
		err = nudge(w.HWND, 0, -1, 0, 0)
	case "mv-d":
		err = nudge(w.HWND, 0, 1, 0, 0)
	case "w-":
		err = nudge(w.HWND, 0, 0, -1, 0)
	case "w+":
		err = nudge(w.HWND, 0, 0, 1, 0)
	case "h-":
		err = nudge(w.HWND, 0, 0, 0, -1)
	case "h+":
		err = nudge(w.HWND, 0, 0, 0, 1)
	default: // snap zones
		err = snapWindow(w.HWND, a)
	}
	if err != nil {
		hint := ""
		if !isElevated() {
			hint = " (¿ventana de administrador? activa Admin)"
		}
		return tea.Batch(refresh, m.say("Windows no dejó moverla: "+err.Error()+hint, true))
	}
	return refresh
}

func (m model) keysWindows(key string) (tea.Model, tea.Cmd) {
	action := map[string]string{
		"enter": "focus", "f": "focus", "x": "close", "delete": "close", "n": "min", "z": "max",
		"shift+left": "left", "shift+right": "right", "shift+up": "top", "shift+down": "bottom",
		"ctrl+left": "mv-l", "ctrl+right": "mv-r", "ctrl+up": "mv-u", "ctrl+down": "mv-d",
		"alt+left": "w-", "alt+right": "w+", "alt+up": "h-", "alt+down": "h+",
		"t": "tile", "c": "cascade", "M": "minall", "C": "center",
	}[key]
	if key == "r" {
		return m, listWinsCmd()
	}
	if action == "" {
		return m, nil
	}
	return m, m.winAction(action)
}

// ---------------------------------------------------------------- view

func (m model) winGlyph(w Win) (string, lipgloss.Style) {
	if r, ok := m.launches[w.Title]; ok {
		if t := toolByID(r.Tool); t != nil {
			return t.Glyph, toolStyle(r.Tool)
		}
	}
	switch {
	case w.Self:
		return "◈", lipgloss.NewStyle().Foreground(cAccent)
	case w.Ours:
		return "◆", lipgloss.NewStyle().Foreground(cAccent)
	}
	return "▢", sDim
}

func winState(w Win) string {
	switch {
	case w.Min:
		return "minimizada"
	case w.Max:
		return "maximizada"
	}
	return fmt.Sprintf("%d×%d", w.Rect.W(), w.Rect.H())
}

func (m model) windowRows() ([]listRow, int) {
	lw := m.leftWidth() - 4
	var rows []listRow
	sel := 0
	group := -1
	for i, w := range m.wins {
		g := 1
		if w.Ours {
			g = 0
		}
		if g != group {
			if group != -1 {
				rows = append(rows, listRow{"", -1})
			}
			head := sLogo.Render("◆ Abiertas por AgentDeck")
			if g == 1 {
				head = sMuted.Bold(true).Render("▢ Otros terminales")
			}
			rows = append(rows, listRow{head, -1})
			group = g
		}
		glyph, gs := m.winGlyph(w)
		title := strings.TrimPrefix(w.Title, titleMark)
		if w.Self {
			title = "AgentDeck (esta ventana)"
		}
		state := winState(w)
		tw := lw - 5 - lipgloss.Width(state)
		if i == m.wIdx {
			sel = len(rows)
			bg := lipgloss.NewStyle().Background(cSel)
			rows = append(rows, listRow{bg.Width(lw).Render(
				gs.Background(cSel).Render(" "+glyph+" ") +
					bg.Foreground(cText).Bold(true).Width(tw).Render(trunc(title, tw)) +
					bg.Foreground(cAccent2).Render(" "+state)), i})
		} else {
			rows = append(rows, listRow{gs.Render(" "+glyph+" ") + sText.Width(tw).Render(trunc(title, tw)) + sDim.Render(" "+state), i})
		}
	}
	return rows, sel
}

func (m model) viewWindows(h int) string {
	rows, sel := m.windowRows()
	a, b := window(len(rows), sel, h-3)
	left := rowTexts(rows[a:b])
	if len(m.wins) == 0 {
		left = append(left, "", sMuted.Render("  No hay terminales abiertos."))
	}
	lines, _ := m.windowDetail(m.w - m.leftWidth() - 4)
	return m.panels(h, "Ventanas", left, strings.Join(lines, "\n"))
}

func button(label, key string, st lipgloss.Style) segment {
	return segment{st.Render(label), "win:" + key}
}

// windowDetail returns the right panel as lines plus the clickable buttons on each line.
func (m model) windowDetail(w int) ([]string, map[int][]segment) {
	btns := map[int][]segment{}
	var lines []string
	add := func(s string) { lines = append(lines, s) }
	row := func(bs ...segment) {
		var segs []segment
		for i, b := range bs {
			if i > 0 {
				segs = append(segs, segment{" ", ""})
			}
			segs = append(segs, b)
		}
		btns[len(lines)] = segs
		add(joinSegments(segs))
	}
	bt := lipgloss.NewStyle().Foreground(cText).Background(cSel).Padding(0, 1)
	bAcc := bt.Foreground(cAccent2)
	bRed := bt.Foreground(cErr)

	win := m.curWin()
	if win == nil {
		add(sMuted.Render("Aquí aparecen los terminales abiertos."))
		add("")
		add(sMuted.Render(wrap("Lo que abras desde AgentDeck lleva la marca ◆ en el título y sale arriba.", w)))
		add("")
		row(button("▦ Mosaico", "tile", bAcc), button("❐ Cascada", "cascade", bAcc))
		return lines, btns
	}
	glyph, gs := m.winGlyph(*win)
	title := strings.TrimPrefix(win.Title, titleMark)
	if win.Self {
		title = "AgentDeck (esta ventana)"
	}
	add(gs.Bold(true).Render(glyph+" ") + sBold.Render(trunc(title, w-3)))
	if r, ok := m.launches[win.Title]; ok {
		t := toolByID(r.Tool)
		sub := r.Account + " · " + shortPath(r.Cwd) + " · " + relTime(r.At)
		if t != nil {
			sub = t.Name + " · " + sub
		}
		add(sDim.Render(trunc(sub, w)))
	} else if win.Class == "ConsoleWindowClass" {
		add(sDim.Render("Consola clásica"))
	} else {
		add(sDim.Render("Windows Terminal"))
	}
	add("")
	r := win.Rect
	state := "normal"
	if win.Min || win.Max {
		state = winState(*win)
	}
	add(sLabel.Render("Estado") + sText.Render(state))
	add(sLabel.Render("Posición") + sText.Render(fmt.Sprintf("%d, %d  ·  %d×%d", r.L, r.T, r.W(), r.H())))
	add("")
	add(sMuted.Render("Ventana"))
	row(button("⤢ Traer", "focus", bAcc), button("▣ Maximizar", "max", bt), button("▁ Minimizar", "min", bt), button("✕ Cerrar", "close", bRed))
	add("")
	add(sMuted.Render("Colocar"))
	row(button("◧ Izquierda", "left", bt), button("◨ Derecha", "right", bt), button("⬒ Arriba", "top", bt), button("⬓ Abajo", "bottom", bt))
	row(button("↖ Cuarto", "tl", bt), button("↗ Cuarto", "tr", bt), button("↙ Cuarto", "bl", bt), button("↘ Cuarto", "br", bt))
	row(button("▏⅓ Izq", "left3", bt), button("▎⅓ Centro", "mid3", bt), button("▕⅓ Der", "right3", bt), button("◫ Centrada", "center", bt))
	add("")
	add(sMuted.Render("Mover") + strings.Repeat(" ", 18) + sMuted.Render("Tamaño"))
	row(button("←", "mv-l", bt), button("→", "mv-r", bt), button("↑", "mv-u", bt), button("↓", "mv-d", bt),
		segment{"   ", ""}, button("ancho −", "w-", bt), button("ancho +", "w+", bt), button("alto −", "h-", bt), button("alto +", "h+", bt))
	add("")
	add(sMuted.Render("Todas las de AgentDeck"))
	row(button("▦ Mosaico", "tile", bAcc), button("❐ Cascada", "cascade", bAcc), button("▁ Minimizar todas", "minall", bt))
	add("")
	add(sDim.Render(wrap("Teclado: ⇧← ⇧→ ⇧↑ ⇧↓ mitades · Ctrl+flechas mover · Alt+flechas tamaño · z maximizar · n minimizar · x cerrar · t mosaico · c cascada", w)))
	return lines, btns
}

// clickWindowPanel handles a click inside the right panel of the Ventanas tab.
func (m model) clickWindowPanel(x, y int) (tea.Model, tea.Cmd) {
	if a := m.windowButtonAt(x, y); a != "" {
		return m, m.winAction(a)
	}
	return m, nil
}

// windowButtonAt maps a screen cell to the action of the button drawn there.
func (m model) windowButtonAt(x, y int) string {
	_, btns := m.windowDetail(m.w - m.leftWidth() - 4)
	line := y - (bodyTop + 1)
	col := x - (m.leftWidth() + 2)
	if k := hitAt(segmentHits(btns[line]), col); strings.HasPrefix(k, "win:") {
		return k[4:]
	}
	return ""
}
