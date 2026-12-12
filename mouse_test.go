package main

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func click(m tea.Model, x, y int) tea.Model {
	m, _ = m.Update(tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	return m
}

func TestClicks(t *testing.T) {
	cfg := loadConfig()
	origCwd, origMode, origRecent := cfg.Cwd, cfg.Mode, append([]string(nil), cfg.RecentDirs...)
	defer func() { cfg.Cwd, cfg.Mode, cfg.RecentDirs = origCwd, origMode, origRecent; cfg.save() }()

	var m tea.Model = newModel(cfg)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 150, Height: 38})
	ss := scanAllSessions(cfg)
	if len(ss) < 5 || len(cfg.Presets) < 4 {
		t.Skip("needs a machine with agent sessions")
	}
	m, _ = m.Update(sessionsMsg(ss))

	// launch list: row 7 under the title is "Codex · Silk Compute"
	m = click(m, 10, listTop+7)
	if got := m.(model).cfg.Presets[m.(model).lIdx].ID; got != "codex-silk" {
		t.Fatalf("launch click selected %s", got)
	}

	// header tab "2 Sesiones"
	head := ansi.Strip(m.View()[:strings.Index(m.View(), "\n")])
	m = click(m, strings.Index(head, "Sesiones")-3, 0) // byte index ≈ cell index after ASCII-ish logo
	if m.(model).tab != tSessions {
		head2 := []rune(head)
		for x := range head2 {
			if string(head2[x:min(x+8, len(head2))]) == "Sesiones" {
				m = click(m, x, 0)
			}
		}
	}
	if m.(model).tab != tSessions {
		t.Fatalf("header click did not switch to sessions")
	}
	m = click(m, 10, listTop+2+2*3+1)
	if m.(model).sIdx != 3 {
		t.Fatalf("session click selected %d", m.(model).sIdx)
	}

	// footer "m modo" cycles the mode
	foot := []rune(ansi.Strip(strings.Split(m.View(), "\n")[36]))
	before := m.(model).cfg.Mode
	for x := range foot {
		if string(foot[x:min(x+6, len(foot))]) == "m modo" {
			m = click(m, x, 36)
			break
		}
	}
	if m.(model).cfg.Mode == before {
		t.Fatalf("footer click did not change mode")
	}

	// dir modal: click the second suggestion
	m, _ = m.Update(keyMsg("d"))
	want := m.(model).suggest[1]
	box := m.(model).overlayBox()
	top := (38 - lipgloss.Height(box)) / 2
	m = click(m, 75, top+6+1)
	if m.(model).modal != mNone || m.(model).cfg.Cwd != want {
		t.Fatalf("dir click: modal=%v cwd=%s want %s", m.(model).modal, m.(model).cfg.Cwd, want)
	}

	// accounts: double click on a second Claude account activates it
	claudes := cfg.accountsFor("claude")
	if len(claudes) < 2 {
		return
	}
	target := claudes[1].Name
	prev := cfg.Active["claude"]
	defer func() { cfg.Active["claude"] = prev }()
	m, _ = m.Update(keyMsg("3"))
	rows, _ := m.(model).accountRows()
	for r, row := range rows {
		if row.idx >= 0 && m.(model).cfg.Accounts[row.idx].Name == target {
			m = click(m, 10, listTop+r)
			m = click(m, 10, listTop+r)
		}
	}
	if m.(model).cfg.Active["claude"] != target {
		t.Fatalf("double click did not activate: %v", m.(model).cfg.Active)
	}
}

// Every button in the Ventanas panel is hit where it is drawn (no window is touched).
func TestWindowButtonsGeometry(t *testing.T) {
	var m tea.Model = newModel(loadConfig())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 150, Height: 40})
	m, _ = m.Update(winsMsg([]Win{{HWND: 1, Title: titleMark + "fake", Ours: true, Rect: RECT{0, 0, 800, 600}}}))
	m, _ = m.Update(keyMsg("4"))
	lines := strings.Split(ansi.Strip(m.View()), "\n")
	want := map[string]string{"◧ Izquierda": "left", "↘ Cuarto": "br", "✕ Cerrar": "close", "▕⅓ Der": "right3",
		"ancho +": "w+", "▦ Mosaico": "tile", "⤢ Traer": "focus"}
	for label, action := range want {
		found := false
		for y, l := range lines {
			r := []rune(l)
			lr := []rune(label)
			for x := m.(model).leftWidth(); x+len(lr) <= len(r); x++ {
				if string(r[x:x+len(lr)]) == label {
					found = true
					if got := m.(model).windowButtonAt(x+1, y); got != action {
						t.Errorf("%s at (%d,%d): got %q want %q", label, x, y, got, action)
					}
				}
			}
		}
		if !found {
			t.Errorf("%s not drawn", label)
		}
	}
}
