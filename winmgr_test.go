package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"
)

// TestLiveWindow opens its own throwaway terminal and drives it.
// Run with DECK_LIVE=1; it never touches other windows.
func TestLiveWindow(t *testing.T) {
	if os.Getenv("DECK_LIVE") == "" {
		t.Skip("set DECK_LIVE=1 to drive a real window")
	}
	enableDPIAwareness()
	const title = titleMark + "deck-test"
	cmd := exec.Command(wtPath(), "-w", "new", "--title", title, "--suppressApplicationTitle", pwshPath(), "-NoLogo", "-NoExit", "-Command", "Write-Host test")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var h uintptr
	for i := 0; i < 50 && h == 0; i++ {
		time.Sleep(200 * time.Millisecond)
		for _, w := range listWindows() {
			if w.Title == title {
				h = w.HWND
			}
		}
	}
	if h == 0 {
		t.Fatal("test window never appeared")
	}
	defer func() {
		closeWindow(h)
		time.Sleep(800 * time.Millisecond)
		for _, w := range listWindows() {
			if w.HWND == h {
				t.Errorf("window still open after close")
			}
		}
	}()
	time.Sleep(500 * time.Millisecond)
	wa := workArea(h)
	near := func(a, b int32) bool { d := a - b; return d > -12 && d < 12 }

	if err := snapWindow(h, "left"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	r := visibleRect(h)
	fmt.Printf("work %+v  left-half %+v\n", wa, r)
	if !near(r.L, wa.L) || !near(r.T, wa.T) || !near(r.R, wa.L+wa.W()/2) || !near(r.B, wa.B) {
		t.Errorf("left snap off: %+v", r)
	}

	snapWindow(h, "br")
	time.Sleep(300 * time.Millisecond)
	r = visibleRect(h)
	fmt.Printf("bottom-right quarter %+v\n", r)
	if !near(r.L, wa.L+wa.W()/2) || !near(r.T, wa.T+wa.H()/2) || !near(r.R, wa.R) {
		t.Errorf("quarter snap off: %+v", r)
	}

	before := visibleRect(h)
	nudge(h, -1, 0, 0, 0)
	time.Sleep(200 * time.Millisecond)
	r = visibleRect(h)
	fmt.Printf("moved left %+v\n", r)
	if !(r.L < before.L) || !near(r.W(), before.W()) {
		t.Errorf("nudge move wrong: %+v -> %+v", before, r)
	}
	before = r
	nudge(h, 0, 0, -1, 0)
	time.Sleep(200 * time.Millisecond)
	r = visibleRect(h)
	fmt.Printf("narrower %+v\n", r)
	if !(r.W() < before.W()) {
		t.Errorf("nudge resize wrong: %+v -> %+v", before, r)
	}

	toggleMaximize(h)
	time.Sleep(300 * time.Millisecond)
	if w := findWin(h); w == nil || !w.Max {
		t.Errorf("not maximized")
	}
	toggleMaximize(h)
	minimizeWindow(h)
	time.Sleep(300 * time.Millisecond)
	if w := findWin(h); w == nil || !w.Min {
		t.Errorf("not minimized")
	}
	tile([]uintptr{h}) // restores and fills the work area
	time.Sleep(300 * time.Millisecond)
	r = visibleRect(h)
	fmt.Printf("tiled alone %+v\n", r)
	if !near(r.W(), wa.W()) || !near(r.H(), wa.H()) {
		t.Errorf("tile wrong: %+v", r)
	}

	// The Ventanas tab lists it under AgentDeck's group.
	var m tea.Model = newModel(loadConfig())
	m, _ = m.Update(tea.WindowSizeMsg{Width: 150, Height: 40})
	m, _ = m.Update(winsMsg(listWindows()))
	m, _ = m.Update(keyMsg("4"))
	view := ansi.Strip(m.View())
	fmt.Println(view)
	if !strings.Contains(view, "deck-test") {
		t.Errorf("window not in the tab")
	}
}

func findWin(h uintptr) *Win {
	for _, w := range listWindows() {
		if w.HWND == h {
			return &w
		}
	}
	return nil
}
