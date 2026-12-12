package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type tabID int

const (
	tLaunch tabID = iota
	tSessions
	tAccounts
	tWindows
)

var tabNames = []string{"Lanzar", "Sesiones", "Cuentas", "Ventanas"}

type modalKind int

const (
	mNone modalKind = iota
	mDir
	mNewAccount
	mConfirmDelete
	mConfirmClose
	mHelp
)

var modes = []string{"window", "tab", "split", "here"}
var modeNames = map[string]string{
	"window": "Ventana nueva",
	"tab":    "Pestaña nueva",
	"split":  "Panel dividido",
	"here":   "Aquí mismo",
}

type sessionsMsg []Session
type statusMsg map[string]AccountStatus
type execDoneMsg struct{ err error }
type clearToastMsg struct{ at time.Time }

type model struct {
	cfg  *Config
	w, h int
	tab  tabID

	// Lanzar
	lIdx      int
	adminFlip map[string]bool

	// Sesiones
	sessions   []Session
	shown      []int
	sIdx       int
	filter     textinput.Model
	filtering  bool
	toolFilter string
	loading    bool
	spin       spinner.Model
	presetPick map[string]int // session id -> offset among the tool's presets

	// Cuentas
	aIdx     int
	statuses map[string]AccountStatus

	modal      modalKind
	input      textinput.Model
	newAccTool string
	suggest    []string
	sugIdx     int

	toast    string
	toastErr bool

	lastClickTab tabID
	lastClickIdx int
	lastClickAt  time.Time

	// Ventanas
	wins       []Win
	wIdx       int
	launches   map[string]LaunchRecord
	closeHWND  uintptr
	closeTitle string
}

func newModel(c *Config) model {
	f := textinput.New()
	f.Placeholder = "buscar título, carpeta, cuenta, id…"
	f.Prompt = "⌕ "
	f.PromptStyle = sKey
	f.TextStyle = sText
	f.PlaceholderStyle = sDim
	in := textinput.New()
	in.Prompt = "› "
	in.PromptStyle = sKey
	in.TextStyle = sText
	in.PlaceholderStyle = sDim
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	sp.Style = lipgloss.NewStyle().Foreground(cAccent)
	return model{cfg: c, filter: f, input: in, spin: sp, loading: true,
		adminFlip: map[string]bool{}, presetPick: map[string]int{}, statuses: map[string]AccountStatus{},
		launches: loadLaunches()}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(m.spin.Tick, m.scanCmd(), m.statusCmd(), listWinsCmd(), winTick())
}

func (m model) scanCmd() tea.Cmd {
	c := m.cfg
	return func() tea.Msg { return sessionsMsg(scanAllSessions(c)) }
}

func (m model) statusCmd() tea.Cmd {
	accs := append([]Account(nil), m.cfg.Accounts...)
	return func() tea.Msg {
		out := statusMsg{}
		for _, a := range accs {
			if t := toolByID(a.Tool); t != nil {
				out[a.Tool+"/"+a.Name] = accountStatus(t, a)
			}
		}
		return out
	}
}

func (m *model) say(s string, isErr bool) tea.Cmd {
	m.toast, m.toastErr = s, isErr
	at := time.Now()
	return tea.Tick(5*time.Second, func(time.Time) tea.Msg { return clearToastMsg{at} })
}

func (m *model) save() {
	if err := m.cfg.save(); err != nil {
		m.toast, m.toastErr = "no pude guardar la config: "+err.Error(), true
	}
}

// ---------------------------------------------------------------- update

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.filter.Width = max(10, m.w/2-10)
		return m, nil
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd
	case sessionsMsg:
		m.sessions = msg
		m.loading = false
		m.applyFilter()
		return m, nil
	case statusMsg:
		m.statuses = msg
		return m, nil
	case execDoneMsg:
		m.loading = true
		cmds := []tea.Cmd{m.scanCmd(), m.statusCmd(), m.spin.Tick}
		if msg.err != nil {
			cmds = append(cmds, m.say("terminó: "+msg.err.Error(), true))
		}
		return m, tea.Batch(cmds...)
	case clearToastMsg:
		m.toast = ""
		return m, nil
	case winsMsg:
		m.setWins(msg)
		return m, nil
	case winTickMsg:
		if m.tab == tWindows && m.modal == mNone {
			return m, tea.Batch(winTick(), listWinsCmd())
		}
		return m, winTick()
	case tea.MouseMsg:
		if msg.Action != tea.MouseActionPress {
			return m, nil
		}
		switch msg.Button {
		case tea.MouseButtonWheelUp:
			if m.modal == mNone {
				m.move(-3)
			}
			return m, nil
		case tea.MouseButtonWheelDown:
			if m.modal == mNone {
				m.move(3)
			}
			return m, nil
		case tea.MouseButtonLeft:
			return m.click(msg.X, msg.Y)
		}
		return m, nil
	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			return m, tea.Quit
		}
		if m.modal != mNone {
			return m.updateModal(msg)
		}
		if m.tab == tSessions && m.filtering {
			return m.updateFilter(msg)
		}
		return m.updateKeys(msg)
	}
	return m, nil
}

func (m *model) move(d int) {
	switch m.tab {
	case tLaunch:
		m.lIdx = clamp(m.lIdx+d, 0, len(m.cfg.Presets)-1)
	case tSessions:
		m.sIdx = clamp(m.sIdx+d, 0, len(m.shown)-1)
	case tAccounts:
		m.aIdx = clamp(m.aIdx+d, 0, len(m.cfg.Accounts)-1)
	case tWindows:
		m.wIdx = clamp(m.wIdx+d, 0, len(m.wins)-1)
	}
}

func (m model) updateKeys(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	switch key {
	case "q":
		return m, tea.Quit
	case "tab":
		m.tab = (m.tab + 1) % tabID(len(tabNames))
		return m, m.onTab()
	case "shift+tab":
		m.tab = (m.tab + tabID(len(tabNames)) - 1) % tabID(len(tabNames))
		return m, m.onTab()
	case "1", "2", "3", "4":
		m.tab = tabID(key[0] - '1')
		return m, m.onTab()
	case "up", "k":
		m.move(-1)
		return m, nil
	case "down", "j":
		m.move(1)
		return m, nil
	case "pgup":
		m.move(-10)
		return m, nil
	case "pgdown":
		m.move(10)
		return m, nil
	case "home", "g":
		m.move(-100000)
		return m, nil
	case "end", "G":
		m.move(100000)
		return m, nil
	case "m":
		i := 0
		for k, v := range modes {
			if v == m.cfg.Mode {
				i = k
			}
		}
		m.cfg.Mode = modes[(i+1)%len(modes)]
		m.save()
		return m, nil
	case "d":
		m.openDirModal()
		return m, textinput.Blink
	case "?":
		m.modal = mHelp
		return m, nil
	case "A":
		m.cfg.NoAdmin = !m.cfg.NoAdmin
		m.save()
		if m.cfg.NoAdmin {
			return m, m.say("admin global desactivado: solo los perfiles marcados se elevan", false)
		}
		if !isElevated() {
			// Reopen elevated so every terminal inherits it, instead of one UAC per launch.
			if err := relaunchElevated(); err == nil {
				return m, tea.Quit
			}
			return m, m.say("admin activado; sin elevar AgentDeck, cada terminal pedirá UAC", false)
		}
		return m, m.say("todos los terminales se abrirán como administrador", false)
	case "o":
		_ = m.cfg.save()
		openInEditor(configPath())
		return m, m.say("config abierta — pulsa R al guardarla para recargar", false)
	case "R":
		m.cfg = loadConfig()
		m.loading = true
		m.lIdx = clamp(m.lIdx, 0, len(m.cfg.Presets)-1)
		m.aIdx = clamp(m.aIdx, 0, len(m.cfg.Accounts)-1)
		return m, tea.Batch(m.scanCmd(), m.statusCmd(), m.spin.Tick, m.say("recargado", false))
	}
	switch m.tab {
	case tLaunch:
		return m.keysLaunch(key)
	case tSessions:
		return m.keysSessions(key)
	case tAccounts:
		return m.keysAccounts(key)
	case tWindows:
		return m.keysWindows(key)
	}
	return m, nil
}

// onTab refreshes what the new tab shows.
func (m model) onTab() tea.Cmd {
	if m.tab == tWindows {
		return listWinsCmd()
	}
	return nil
}

func (m model) keysLaunch(key string) (tea.Model, tea.Cmd) {
	if len(m.cfg.Presets) == 0 {
		return m, nil
	}
	p := m.cfg.Presets[m.lIdx]
	switch key {
	case "enter":
		return m, m.launch(p, LaunchNew, nil, nil)
	case "c":
		return m, m.launch(p, LaunchContinue, nil, nil)
	case "r":
		return m, m.launch(p, LaunchPick, nil, nil)
	case "left", "h":
		m.cfg.cycleAccount(p.Tool, -1)
		m.save()
	case "right", "l":
		m.cfg.cycleAccount(p.Tool, 1)
		m.save()
	case "i":
		a := m.cfg.activeAccount(p.Tool)
		return m, m.launch(loginPreset(p.Tool), LaunchLogin, nil, &a)
	case "!":
		m.adminFlip[p.ID] = !m.adminFlip[p.ID]
	}
	return m, nil
}

func (m model) keysSessions(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "/":
		m.filtering = true
		m.filter.Focus()
		return m, textinput.Blink
	case "esc":
		m.filter.SetValue("")
		m.applyFilter()
		return m, nil
	case "t":
		order := []string{"", "claude", "codex", "kimi"}
		i := 0
		for k, v := range order {
			if v == m.toolFilter {
				i = k
			}
		}
		m.toolFilter = order[(i+1)%len(order)]
		m.applyFilter()
		return m, nil
	case "r":
		m.loading = true
		return m, tea.Batch(m.scanCmd(), m.spin.Tick)
	}
	s := m.curSession()
	if s == nil {
		return m, nil
	}
	switch key {
	case "enter":
		p := m.sessionPreset(*s)
		return m, m.launch(p, LaunchResume, s, nil)
	case "p":
		m.presetPick[s.ID]++
	case "e":
		if s.Cwd != "" {
			openPath(s.Cwd)
		}
	case "y":
		if err := copyClipboard(s.ID); err == nil {
			return m, m.say("id copiado: "+s.ID, false)
		}
	}
	return m, nil
}

func (m model) keysAccounts(key string) (tea.Model, tea.Cmd) {
	if len(m.cfg.Accounts) == 0 {
		return m, nil
	}
	a := m.cfg.Accounts[m.aIdx]
	t := toolByID(a.Tool)
	switch key {
	case "enter", " ":
		m.cfg.Active[a.Tool] = a.Name
		m.save()
		return m, m.say(fmt.Sprintf("%s usará ahora la cuenta %s", t.Name, a.Name), false)
	case "n":
		m.modal = mNewAccount
		m.newAccTool = a.Tool
		m.input.SetValue("")
		m.input.Placeholder = "nombre de la cuenta (p. ej. trabajo, alt2)"
		m.input.Focus()
		return m, textinput.Blink
	case "i":
		return m, m.launch(loginPreset(a.Tool), LaunchLogin, nil, &a)
	case "x", "delete":
		if a.Home == "" {
			return m, m.say("la cuenta principal no se quita", true)
		}
		m.modal = mConfirmDelete
		return m, nil
	case "e":
		openPath(accountHome(t, a))
	case "s":
		m.loading = true
		return m, tea.Batch(m.statusCmd(), m.spin.Tick)
	case "left", "right", "h", "l":
		// jump to the previous/next tool group
		d := 1
		if key == "left" || key == "h" {
			d = -1
		}
		for i := m.aIdx + d; i >= 0 && i < len(m.cfg.Accounts); i += d {
			if m.cfg.Accounts[i].Tool != a.Tool {
				m.aIdx = i
				break
			}
		}
	}
	return m, nil
}

func (m model) updateFilter(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch k.String() {
	case "esc":
		m.filtering = false
		m.filter.Blur()
		if m.filter.Value() != "" {
			m.filter.SetValue("")
			m.applyFilter()
		}
		return m, nil
	case "enter":
		m.filtering = false
		m.filter.Blur()
		if s := m.curSession(); s != nil {
			return m, m.launch(m.sessionPreset(*s), LaunchResume, s, nil)
		}
		return m, nil
	case "up", "down", "pgup", "pgdown":
		d := map[string]int{"up": -1, "down": 1, "pgup": -10, "pgdown": 10}[k.String()]
		m.move(d)
		return m, nil
	}
	var cmd tea.Cmd
	m.filter, cmd = m.filter.Update(k)
	m.applyFilter()
	return m, cmd
}

func (m model) updateModal(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := k.String()
	switch m.modal {
	case mHelp:
		m.modal = mNone
		return m, nil
	case mConfirmClose:
		m.modal = mNone
		if key == "y" || key == "s" {
			closeWindow(m.closeHWND)
			return m, tea.Batch(tea.Tick(300*time.Millisecond, func(time.Time) tea.Msg { return winsMsg(listWindows()) }),
				m.say("cerrando "+strings.TrimPrefix(m.closeTitle, titleMark), false))
		}
		return m, nil
	case mConfirmDelete:
		if key == "y" || key == "s" {
			a := m.cfg.Accounts[m.aIdx]
			m.cfg.removeAccount(a)
			m.aIdx = clamp(m.aIdx, 0, len(m.cfg.Accounts)-1)
			m.save()
			m.modal = mNone
			return m, m.say("cuenta quitada de la lista (su carpeta sigue en disco)", false)
		}
		m.modal = mNone
		return m, nil
	case mNewAccount:
		switch key {
		case "esc":
			m.modal = mNone
			return m, nil
		case "enter":
			a, err := m.cfg.createAccount(m.newAccTool, m.input.Value())
			if err != nil {
				return m, m.say(err.Error(), true)
			}
			m.modal = mNone
			m.cfg.Active[a.Tool] = a.Name
			m.save()
			for i, x := range m.cfg.Accounts {
				if x.Tool == a.Tool && x.Name == a.Name {
					m.aIdx = i
				}
			}
			return m, tea.Batch(m.launch(loginPreset(a.Tool), LaunchLogin, nil, &a), m.statusCmd())
		}
	case mDir:
		switch key {
		case "esc":
			m.modal = mNone
			return m, nil
		case "enter":
			v := strings.TrimSpace(m.input.Value())
			if m.sugIdx >= 0 && m.sugIdx < len(m.suggest) {
				v = m.suggest[m.sugIdx]
			}
			v = expand(strings.Trim(v, `"`))
			if fi, err := os.Stat(v); err != nil || !fi.IsDir() {
				return m, m.say("esa carpeta no existe: "+v, true)
			}
			m.cfg.Cwd = filepath.Clean(v)
			m.cfg.addRecentDir(m.cfg.Cwd)
			m.save()
			m.modal = mNone
			return m, nil
		case "up":
			m.sugIdx = clamp(m.sugIdx-1, -1, len(m.suggest)-1)
			return m, nil
		case "down":
			m.sugIdx = clamp(m.sugIdx+1, -1, len(m.suggest)-1)
			return m, nil
		case "tab":
			if len(m.suggest) > 0 {
				i := max(m.sugIdx, 0)
				v := m.suggest[i]
				if !strings.HasSuffix(v, `\`) {
					v += `\`
				}
				m.input.SetValue(v)
				m.input.CursorEnd()
				m.refreshSuggest()
			}
			return m, nil
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(k)
	if m.modal == mDir {
		m.refreshSuggest()
	}
	return m, cmd
}

func (m *model) openDirModal() {
	m.modal = mDir
	m.input.Placeholder = `C:\ruta\al\proyecto  (Tab completa, ↑↓ recientes)`
	m.input.SetValue("")
	m.input.Focus()
	m.refreshSuggest()
}

// refreshSuggest: recent dirs when empty, otherwise subfolders matching the typed prefix.
func (m *model) refreshSuggest() {
	v := expand(strings.Trim(m.input.Value(), `"`))
	m.sugIdx = -1
	m.suggest = nil
	if v == "" {
		m.suggest = append(m.suggest, m.cfg.RecentDirs...)
		seen := map[string]bool{}
		for _, d := range m.suggest {
			seen[strings.ToLower(d)] = true
		}
		for _, s := range m.sessions {
			if s.Cwd != "" && !seen[strings.ToLower(s.Cwd)] && len(m.suggest) < 12 && exists(s.Cwd) {
				seen[strings.ToLower(s.Cwd)] = true
				m.suggest = append(m.suggest, s.Cwd)
			}
		}
		if len(m.suggest) > 0 {
			m.sugIdx = 0
		}
		return
	}
	dir, prefix := filepath.Split(v)
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() && strings.HasPrefix(strings.ToLower(e.Name()), strings.ToLower(prefix)) && !strings.HasPrefix(e.Name(), "$") {
			m.suggest = append(m.suggest, filepath.Join(dir, e.Name()))
			if len(m.suggest) >= 12 {
				break
			}
		}
	}
}

func (m *model) applyFilter() {
	q := strings.ToLower(strings.TrimSpace(m.filter.Value()))
	words := strings.Fields(q)
	m.shown = m.shown[:0]
	for i, s := range m.sessions {
		if m.toolFilter != "" && s.Tool != m.toolFilter {
			continue
		}
		hay := strings.ToLower(s.Title + " " + s.Cwd + " " + s.Account.Name + " " + s.ID + " " + s.Tool + " " + s.LastPrompt + " " + s.Provider + " " + s.Model)
		ok := true
		for _, w := range words {
			if !strings.Contains(hay, w) {
				ok = false
				break
			}
		}
		if ok {
			m.shown = append(m.shown, i)
		}
	}
	m.sIdx = clamp(m.sIdx, 0, len(m.shown)-1)
}

func (m model) curSession() *Session {
	if m.sIdx < 0 || m.sIdx >= len(m.shown) {
		return nil
	}
	return &m.sessions[m.shown[m.sIdx]]
}

func (m model) sessionPreset(s Session) Preset {
	base := presetForSession(m.cfg, s)
	off := m.presetPick[s.ID]
	if off == 0 {
		return base
	}
	var list []Preset
	start := 0
	for _, p := range m.cfg.Presets {
		if p.Tool == s.Tool {
			if p.ID == base.ID {
				start = len(list)
			}
			list = append(list, p)
		}
	}
	if len(list) == 0 {
		return base
	}
	return list[(start+off)%len(list)]
}

// wantAdmin: everything is elevated unless he turned it off (A); then the
// preset's own admin flag, flipped with !, decides.
func (m model) wantAdmin(p Preset) bool {
	if !m.cfg.NoAdmin {
		return true
	}
	return p.Admin != m.adminFlip[p.ID]
}

func loginPreset(tool string) Preset {
	t := toolByID(tool)
	return Preset{ID: "login-" + tool, Name: "Login " + t.Name, Tool: tool}
}

// launch builds the script and opens it where the current mode says.
func (m *model) launch(p Preset, kind LaunchKind, sess *Session, acc *Account) tea.Cmd {
	t := toolByID(p.Tool)
	if t == nil {
		return m.say("herramienta desconocida: "+p.Tool, true)
	}
	if kind == LaunchPick && t.PickArgs == nil {
		return m.say(t.Name+" no tiene selector de sesiones; uso 'continuar'", true)
	}
	if kind == LaunchContinue && t.ContinueArgs == nil {
		return m.say(t.Name+" no sabe continuar sesiones", true)
	}
	if kind == LaunchLogin && t.LoginArgs == nil && t.LoginHint == "" {
		return m.say(t.Name+" no tiene login propio", true)
	}
	a := m.cfg.activeAccount(p.Tool)
	if acc != nil {
		a = *acc
	}
	cwd := m.cfg.Cwd
	title := p.Name
	if sess != nil {
		a = sess.Account
		if sess.Cwd != "" && exists(sess.Cwd) {
			cwd = sess.Cwd
		}
		title = trunc(sess.Title, 34)
	}
	if kind == LaunchLogin {
		title = "Login " + t.Name + " · " + a.Name
		cwd = home()
	} else if a.Name != defaultAccount && (!p.IgnoreAccount || sess != nil) {
		title += " · " + a.Name
	}
	admin := m.wantAdmin(p)
	mode := m.cfg.Mode
	if admin && mode == "here" {
		mode = "window"
	}
	title = titleMark + title
	r := LaunchReq{Preset: p, Account: a, Kind: kind, Cwd: cwd, Mode: mode, Admin: admin, Title: title}
	if sess != nil {
		r.Session = sess.ID
	}
	script, err := buildScript(m.cfg, r)
	if err != nil {
		return m.say("no pude crear el lanzador: "+err.Error(), true)
	}
	if kind != LaunchLogin {
		m.cfg.addRecentDir(cwd)
		m.save()
	}
	if mode == "here" {
		return tea.ExecProcess(hereCommand(script, cwd), func(err error) tea.Msg { return execDoneMsg{err} })
	}
	if err := launchExternal(script, r); err != nil {
		return m.say("no se pudo abrir: "+err.Error(), true)
	}
	m.launches[title] = LaunchRecord{Title: title, Tool: p.Tool, Account: a.Name, Cwd: cwd, At: time.Now()}
	saveLaunches(m.launches)
	verb := map[LaunchKind]string{LaunchNew: "abierto", LaunchContinue: "continuando", LaunchPick: "selector abierto",
		LaunchResume: "restaurando", LaunchLogin: "login abierto"}[kind]
	return m.say(fmt.Sprintf("%s %s  ·  %s", t.Glyph, verb, title), false)
}

// ---------------------------------------------------------------- view

func (m model) View() string {
	if m.w == 0 {
		return ""
	}
	header := m.viewHeader()
	footer := m.viewFooter()
	bodyH := m.h - lipgloss.Height(header) - lipgloss.Height(footer)
	var body string
	switch m.tab {
	case tLaunch:
		body = m.viewLaunch(bodyH)
	case tSessions:
		body = m.viewSessions(bodyH)
	case tAccounts:
		body = m.viewAccounts(bodyH)
	case tWindows:
		body = m.viewWindows(bodyH)
	}
	body = lipgloss.NewStyle().Height(bodyH).MaxHeight(bodyH).Render(body)
	screen := lipgloss.JoinVertical(lipgloss.Left, header, body, footer)
	if m.modal != mNone {
		return m.overlay(screen)
	}
	return screen
}

// hit is a clickable span on one screen row; key is replayed as a key press.
type hit struct {
	x0, x1 int
	key    string
}

type segment struct {
	text string
	key  string
}

func (m model) headerSegments() []segment {
	segs := []segment{{sLogo.Render(" ◆ AgentDeck "), ""}, {"  ", ""}}
	for i, n := range tabNames {
		label := fmt.Sprintf("%d %s", i+1, n)
		st := sTab
		if tabID(i) == m.tab {
			st = sTabOn
		}
		segs = append(segs, segment{st.Render(label), fmt.Sprint(i + 1)})
	}
	var right []segment
	if !m.cfg.NoAdmin {
		adm := "⛨ Admin"
		if !isElevated() {
			adm += " (UAC)"
		}
		right = append(right, segment{sChip.Foreground(cWarn).Render(adm), "A"}, segment{" ", ""})
	} else {
		// always visible, so admin can be switched back on with a click
		right = append(right, segment{sChip.Foreground(cDim).Render("○ Sin admin"), "A"}, segment{" ", ""})
	}
	right = append(right,
		segment{sChip.Render("▣ " + trunc(m.cfg.Cwd, max(12, m.w/3))), "d"}, segment{" ", ""},
		segment{sChip.Foreground(cAccent2).Render("⧉ " + modeNames[m.cfg.Mode]), "m"}, segment{" ", ""})
	lw, rw := 0, 0
	for _, s := range segs {
		lw += lipgloss.Width(s.text)
	}
	for _, s := range right {
		rw += lipgloss.Width(s.text)
	}
	segs = append(segs, segment{strings.Repeat(" ", max(1, m.w-lw-rw)), ""})
	return append(segs, right...)
}

func (m model) footerSegments() []segment {
	var hints [][3]string // label, text, key
	switch m.tab {
	case tLaunch:
		hints = [][3]string{{"⏎", "nueva", "enter"}, {"c", "continuar", "c"}, {"r", "elegir sesión", "r"}, {"←→", "cuenta", "right"}, {"i", "login", "i"}, {"!", "admin", "!"}}
	case tSessions:
		if m.filtering {
			hints = [][3]string{{"escribe", "filtrar", ""}, {"⏎", "restaurar", "enter"}, {"↑↓", "mover", ""}, {"esc", "limpiar", "esc"}}
		} else {
			hints = [][3]string{{"⏎", "restaurar", "enter"}, {"/", "buscar", "/"}, {"t", "herramienta", "t"}, {"p", "perfil", "p"}, {"e", "carpeta", "e"}, {"y", "copiar id", "y"}, {"r", "refrescar", "r"}}
		}
	case tAccounts:
		hints = [][3]string{{"⏎", "usar", "enter"}, {"n", "nueva cuenta", "n"}, {"i", "login", "i"}, {"x", "quitar", "x"}, {"e", "carpeta", "e"}, {"s", "estado", "s"}}
	case tWindows:
		hints = [][3]string{{"⏎", "traer", "enter"}, {"x", "cerrar", "x"}, {"n", "minimizar", "n"}, {"z", "maximizar", "z"}, {"t", "mosaico", "t"}, {"c", "cascada", "c"}}
	}
	hints = append(hints, [3]string{"d", "carpeta", "d"}, [3]string{"m", "modo", "m"}, [3]string{"?", "ayuda", "?"}, [3]string{"q", "salir", "q"})
	segs := []segment{{" ", ""}}
	for i, h := range hints {
		if i > 0 {
			segs = append(segs, segment{sDim.Render("  ·  "), ""})
		}
		segs = append(segs, segment{sKey.Render(h[0]) + " " + sMuted.Render(h[1]), h[2]})
	}
	return segs
}

func joinSegments(segs []segment) string {
	var b strings.Builder
	for _, s := range segs {
		b.WriteString(s.text)
	}
	return b.String()
}

func segmentHits(segs []segment) []hit {
	var out []hit
	x := 0
	for _, s := range segs {
		w := lipgloss.Width(s.text)
		if s.key != "" {
			out = append(out, hit{x, x + w, s.key})
		}
		x += w
	}
	return out
}

func (m model) viewHeader() string {
	return joinSegments(m.headerSegments()) + "\n" + sDim.Render(strings.Repeat("─", m.w))
}

func (m model) viewFooter() string {
	line := joinSegments(m.footerSegments())
	toast := ""
	if m.toast != "" {
		st := sOK
		if m.toastErr {
			st = sErr
		}
		toast = " " + st.Render(trunc(m.toast, m.w-2))
	}
	return sDim.Render(strings.Repeat("─", m.w)) + "\n" + ansi.Truncate(line, m.w, "…") + "\n" + toast
}

func (m model) panels(h int, leftTitle string, left []string, right string) string {
	lw := max(34, m.w*45/100)
	rw := m.w - lw
	leftBox := sPanelFocus.Width(lw - 2).Height(h - 2).Render(sBold.Render(leftTitle) + "\n" + strings.Join(left, "\n"))
	rightBox := sPanel.Width(rw - 2).Height(h - 2).Render(right)
	return lipgloss.JoinHorizontal(lipgloss.Top, leftBox, rightBox)
}

// window returns the slice of rows to show so that sel stays visible.
func window(n, sel, height int) (int, int) {
	if n <= height {
		return 0, n
	}
	start := sel - height/2
	start = clamp(start, 0, n-height)
	return start, start + height
}

// listRow is one line of a left-hand list; idx is the item it selects (-1 = header/blank).
type listRow struct {
	text string
	idx  int
}

func (m model) leftWidth() int { return max(34, m.w*45/100) }

func (m model) launchRows() ([]listRow, int) {
	lw := m.leftWidth() - 4
	var rows []listRow
	selRow := 0
	lastTool := ""
	for i, p := range m.cfg.Presets {
		if p.Tool != lastTool {
			t := toolByID(p.Tool)
			if t == nil {
				continue
			}
			if lastTool != "" {
				rows = append(rows, listRow{"", -1})
			}
			acc := m.cfg.activeAccount(p.Tool)
			head := toolStyle(p.Tool).Bold(true).Render(t.Glyph+" "+t.Name) + sDim.Render("  ·  "+acc.Name)
			rows = append(rows, listRow{head, -1})
			lastTool = p.Tool
		}
		name := p.Name
		badge := ""
		if m.cfg.NoAdmin && m.wantAdmin(p) {
			badge = sWarn.Render(" ⛨")
		}
		if i == m.lIdx {
			selRow = len(rows)
			line := lipgloss.NewStyle().Background(cSel).Foreground(cText).Bold(true).Width(lw).
				Render(" " + toolStyle(p.Tool).Background(cSel).Render("▌") + " " + trunc(name, lw-6) + badge)
			rows = append(rows, listRow{line, i})
		} else {
			rows = append(rows, listRow{"   " + sText.Render(trunc(name, lw-6)) + badge, i})
		}
	}
	return rows, selRow
}

func rowTexts(rows []listRow) []string {
	out := make([]string, len(rows))
	for i, r := range rows {
		out[i] = r.text
	}
	return out
}

func (m model) viewLaunch(h int) string {
	rows, sel := m.launchRows()
	a, b := window(len(rows), sel, h-3)
	return m.panels(h, "Perfiles", rowTexts(rows[a:b]), m.launchDetail(m.w-m.leftWidth()-4))
}

func (m model) launchDetail(w int) string {
	if len(m.cfg.Presets) == 0 {
		return sMuted.Render("No hay perfiles. Pulsa o para editar la config.")
	}
	p := m.cfg.Presets[m.lIdx]
	t := toolByID(p.Tool)
	if t == nil {
		return sErr.Render("herramienta desconocida: " + p.Tool)
	}
	var b strings.Builder
	b.WriteString(toolStyle(p.Tool).Bold(true).Render(t.Glyph+" "+p.Name) + "\n")
	if p.Desc != "" {
		b.WriteString(sMuted.Render(wrap(p.Desc, w)) + "\n")
	}
	b.WriteString("\n")
	field := func(label, val string) { b.WriteString(sLabel.Render(label) + val + "\n") }

	acc := m.cfg.activeAccount(p.Tool)
	if p.IgnoreAccount {
		field("Cuenta", sMuted.Render("clave API del perfil — no usa cuentas"))
	} else {
		n := len(m.cfg.accountsFor(p.Tool))
		st := m.statuses[acc.Tool+"/"+acc.Name]
		val := sKey.Render("◂ ") + sBold.Render(acc.Name) + sKey.Render(" ▸") + sDim.Render(fmt.Sprintf("  %d disponibles", n))
		field("Cuenta", val)
		field("", statusText(st))
	}
	field("Carpeta", sText.Render(trunc(m.cfg.Cwd, w-12)))
	field("Terminal", sText.Render(modeNames[m.cfg.Mode]))
	if m.wantAdmin(p) {
		v := "sí"
		if !isElevated() {
			v += " — pedirá elevación (UAC)"
		}
		field("Admin", sWarn.Render(v))
	} else {
		field("Admin", sMuted.Render("no"))
	}
	bin := resolveBin(m.cfg, t)
	if !exists(bin) {
		field("Binario", sErr.Render("no encontrado: "+t.Bin))
	}
	b.WriteString("\n" + sMuted.Render("Comando") + "\n")
	b.WriteString(sCode.Width(w).Render(wrap(commandPreview(m.cfg, LaunchReq{Preset: p, Kind: LaunchNew}), w-2)) + "\n")

	var env []string
	for k := range t.YoloEnv {
		env = append(env, k)
	}
	for k := range p.Env {
		env = append(env, k)
	}
	sort.Strings(env)
	for _, e := range p.EnvFromUser {
		if i := strings.Index(e, "=>"); i > 0 {
			e = e[i+2:] + " ← " + e[:i]
		}
		env = append(env, e+" (usuario)")
	}
	if len(env) > 0 {
		b.WriteString("\n" + sMuted.Render("Entorno") + "\n" + sDim.Render(wrap(strings.Join(env, ", "), w)) + "\n")
	}
	if len(p.Pre) > 0 {
		b.WriteString("\n" + sMuted.Render("Antes de abrir") + "\n" + sDim.Render(wrap(strings.Join(p.Pre, "\n"), w)) + "\n")
	}
	b.WriteString("\n")
	acts := []string{sKey.Render("⏎") + " nueva sesión", sKey.Render("c") + " continuar última"}
	if t.PickArgs != nil {
		acts = append(acts, sKey.Render("r")+" elegir sesión")
	}
	b.WriteString(sText.Render(strings.Join(acts, "    ")))
	return b.String()
}

func statusText(st AccountStatus) string {
	switch {
	case st.Unknown:
		return sMuted.Render("estado desconocido")
	case st.LoggedIn && st.Identity != "":
		return sOK.Render("● ") + sText.Render(st.Identity)
	case st.LoggedIn:
		return sOK.Render("● sesión iniciada")
	default:
		return sWarn.Render("○ sin login — pulsa i")
	}
}

func (m model) viewSessions(h int) string {
	lw := max(34, m.w*45/100) - 4
	var left []string
	tf := "todas"
	if m.toolFilter != "" {
		tf = toolByID(m.toolFilter).Name
	}
	count := fmt.Sprintf("%d", len(m.shown))
	if m.loading {
		count = m.spin.View() + " leyendo"
	}
	left = append(left, m.filter.View())
	left = append(left, sDim.Render(fmt.Sprintf("%s · %s sesiones", tf, count)))
	rowsH := (h - 5) / 2
	a, b := window(len(m.shown), m.sIdx, rowsH)
	for i := a; i < b; i++ {
		s := m.sessions[m.shown[i]]
		t := toolByID(s.Tool)
		when := relTime(s.Updated)
		titleW := lw - 5 - lipgloss.Width(when)
		when = " " + when
		sub := s.Account.Name + " · " + shortPath(s.Cwd)
		if s.Model != "" {
			sub = s.Account.Name + " · " + s.Model + " · " + shortPath(s.Cwd)
		}
		if i == m.sIdx {
			st := lipgloss.NewStyle().Background(cSel).Width(lw)
			l1 := st.Render(toolStyle(s.Tool).Background(cSel).Render(" "+t.Glyph+" ") +
				lipgloss.NewStyle().Background(cSel).Foreground(cText).Bold(true).Width(titleW).Render(trunc(s.Title, titleW)) +
				lipgloss.NewStyle().Background(cSel).Foreground(cAccent2).Render(when))
			l2 := st.Render(lipgloss.NewStyle().Background(cSel).Foreground(cMuted).Render("   " + trunc(sub, lw-4)))
			left = append(left, l1, l2)
		} else {
			l1 := toolStyle(s.Tool).Render(" "+t.Glyph+" ") + sText.Width(titleW).Render(trunc(s.Title, titleW)) + sDim.Render(when)
			left = append(left, l1, sDim.Render("   "+trunc(sub, lw-4)))
		}
	}
	if !m.loading && len(m.shown) == 0 {
		left = append(left, "", sMuted.Render("  nada por aquí"))
	}
	return m.panels(h, "Sesiones", left, m.sessionDetail(m.w-m.leftWidth()-4))
}

func (m model) sessionDetail(w int) string {
	s := m.curSession()
	if s == nil {
		return sMuted.Render("Elige una sesión para ver su detalle.\n\nClaude, Codex y Kimi guardan su historial;\nde todas las cuentas aparece aquí junto.")
	}
	t := toolByID(s.Tool)
	p := m.sessionPreset(*s)
	var b strings.Builder
	b.WriteString(toolStyle(s.Tool).Bold(true).Render(t.Glyph+" "+t.Name) + "\n")
	b.WriteString(sBold.Render(wrap(s.Title, w)) + "\n\n")
	field := func(label, val string) { b.WriteString(sLabel.Render(label) + val + "\n") }
	field("Cuenta", sText.Render(s.Account.Name))
	if s.Model != "" {
		field("Modelo", sKey.Render(s.Model))
	}
	field("Perfil", sKey.Render(p.Name)+sDim.Render("  (p cambia)"))
	field("Carpeta", sText.Render(trunc(s.Cwd, w-12)))
	if s.Cwd != "" && !exists(s.Cwd) {
		field("", sWarn.Render("la carpeta ya no existe: se abrirá en la actual"))
	}
	field("Última vez", sText.Render(s.Updated.Format("02/01/2006 15:04"))+sDim.Render("  "+relTime(s.Updated)))
	field("ID", sDim.Render(s.ID))
	if s.Provider != "" {
		field("Proveedor", sDim.Render(s.Provider))
	}
	if s.LastPrompt != "" {
		b.WriteString("\n" + sMuted.Render("Último mensaje") + "\n")
		lp := s.LastPrompt
		if len([]rune(lp)) > 600 {
			lp = string([]rune(lp)[:600]) + "…"
		}
		b.WriteString(sText.Render(wrap(lp, w)) + "\n")
	}
	b.WriteString("\n" + sKey.Render("⏎") + sText.Render(" restaurar en ") + sText.Render(strings.ToLower(modeNames[m.cfg.Mode])))
	return b.String()
}

func (m model) viewAccounts(h int) string {
	rows, sel := m.accountRows()
	a, b := window(len(rows), sel, h-3)
	return m.panels(h, "Cuentas", rowTexts(rows[a:b]), m.accountDetail(m.w-m.leftWidth()-4))
}

func (m model) accountRows() ([]listRow, int) {
	lw := m.leftWidth() - 4
	var rows []listRow
	selRow := 0
	last := ""
	for i, a := range m.cfg.Accounts {
		t := toolByID(a.Tool)
		if t == nil {
			continue
		}
		if a.Tool != last {
			if last != "" {
				rows = append(rows, listRow{"", -1})
			}
			rows = append(rows, listRow{toolStyle(a.Tool).Bold(true).Render(t.Glyph + " " + t.Name), -1})
			last = a.Tool
		}
		active := m.cfg.activeAccount(a.Tool).Name == a.Name
		star := "  "
		if active {
			star = sWarn.Render("★ ")
		}
		st := m.statuses[a.Tool+"/"+a.Name]
		dot := sWarn.Render("○")
		if st.LoggedIn {
			dot = sOK.Render("●")
		} else if st.Unknown {
			dot = sDim.Render("·")
		}
		ident := st.Identity
		nameW := 16
		line := star + dot + " " + lipgloss.NewStyle().Width(nameW).Render(trunc(a.Name, nameW)) + " "
		identW := lw - lipgloss.Width(line) - 2
		if i == m.aIdx {
			selRow = len(rows)
			rows = append(rows, listRow{lipgloss.NewStyle().Background(cSel).Width(lw).Bold(true).Foreground(cText).
				Render(line + lipgloss.NewStyle().Foreground(cMuted).Render(trunc(ident, identW))), i})
		} else {
			rows = append(rows, listRow{sText.Render(line) + sDim.Render(trunc(ident, identW)), i})
		}
	}
	return rows, selRow
}

func (m model) accountDetail(w int) string {
	if len(m.cfg.Accounts) == 0 {
		return ""
	}
	a := m.cfg.Accounts[m.aIdx]
	t := toolByID(a.Tool)
	st := m.statuses[a.Tool+"/"+a.Name]
	var b strings.Builder
	b.WriteString(toolStyle(a.Tool).Bold(true).Render(t.Glyph+" "+t.Name) + sDim.Render("  ·  ") + sBold.Render(a.Name) + "\n\n")
	field := func(label, val string) { b.WriteString(sLabel.Render(label) + val + "\n") }
	field("Estado", statusText(st))
	if m.cfg.activeAccount(a.Tool).Name == a.Name {
		field("En uso", sWarn.Render("★ cuenta activa de "+t.Name))
	} else {
		field("En uso", sMuted.Render("no — ⏎ para activarla"))
	}
	field("Carpeta", sText.Render(trunc(accountHome(t, a), w-12)))
	if a.Home == "" {
		field("", sDim.Render("la ubicación por defecto de "+t.Name))
	} else {
		field("Aislada con", sDim.Render(strings.Join(t.HomeEnv, ", ")))
	}
	n := 0
	for _, s := range m.sessions {
		if s.Account.Tool == a.Tool && s.Account.Name == a.Name {
			n++
		}
	}
	if a.Tool == "claude" || a.Tool == "codex" || a.Tool == "kimi" {
		field("Sesiones", sText.Render(fmt.Sprint(n)))
	}
	b.WriteString("\n" + sMuted.Render(wrap("Cada cuenta vive en su propia carpeta, así que puedes tener varias abiertas a la vez. "+
		"Una cuenta nueva copia tu configuración (ajustes, AGENTS/CLAUDE.md, perfiles) y abre el login.", w)) + "\n")
	if t.LoginHint != "" {
		b.WriteString("\n" + sWarn.Render(wrap(t.LoginHint, w)) + "\n")
	}
	return b.String()
}

func (m model) overlay(base string) string {
	return lipgloss.Place(m.w, m.h, lipgloss.Center, lipgloss.Center, m.overlayBox(),
		lipgloss.WithWhitespaceChars(" "), lipgloss.WithWhitespaceForeground(cDim))
}

func (m model) overlayBox() string {
	var box string
	bw := min(76, m.w-4)
	switch m.modal {
	case mHelp:
		box = sPanelFocus.Width(bw).Render(helpText())
	case mConfirmClose:
		box = sPanelFocus.BorderForeground(cErr).Width(bw).Render(
			sBold.Render("¿Cerrar «"+trunc(strings.TrimPrefix(m.closeTitle, titleMark), bw-14)+"»?") + "\n\n" +
				sMuted.Render(wrap("Se cierran sus pestañas y los agentes que estén corriendo en ellas. Si tiene varias, Windows Terminal te pedirá confirmación.", bw-4)) + "\n\n" +
				sKey.Render("y") + " sí    " + sKey.Render("cualquier otra") + " no")
	case mConfirmDelete:
		a := m.cfg.Accounts[m.aIdx]
		box = sPanelFocus.BorderForeground(cErr).Width(bw).Render(
			sBold.Render("¿Quitar la cuenta "+a.Name+"?") + "\n\n" +
				sMuted.Render("Desaparece de la lista; su carpeta queda en disco:\n"+accountHome(toolByID(a.Tool), a)) + "\n\n" +
				sKey.Render("y") + " sí    " + sKey.Render("cualquier otra") + " no")
	case mNewAccount:
		t := toolByID(m.newAccTool)
		m.input.Width = bw - 6
		box = sPanelFocus.Width(bw).Render(
			toolStyle(t.ID).Bold(true).Render(t.Glyph+" Nueva cuenta de "+t.Name) + "\n\n" +
				m.input.View() + "\n\n" +
				sMuted.Render(wrap("Se crea "+fmt.Sprintf(t.NewHome, "<nombre>")+", se copia tu configuración y se abre el login en un terminal nuevo.", bw-4)) + "\n\n" +
				sKey.Render("⏎") + " crear    " + sKey.Render("esc") + " cancelar")
	case mDir:
		m.input.Width = bw - 6
		var sug []string
		for i, s := range m.suggest {
			if i == m.sugIdx {
				sug = append(sug, lipgloss.NewStyle().Background(cSel).Foreground(cText).Width(bw-4).Render(" ▸ "+trunc(s, bw-8)))
			} else {
				sug = append(sug, sDim.Render("   "+trunc(s, bw-8)))
			}
		}
		title := "Carpeta de trabajo"
		hint := "recientes y carpetas de tus sesiones"
		if m.input.Value() != "" {
			hint = "subcarpetas"
		}
		box = sPanelFocus.Width(bw).Render(
			sBold.Render(title) + sDim.Render("   ahora: "+trunc(m.cfg.Cwd, bw-30)) + "\n\n" +
				m.input.View() + "\n\n" + sMuted.Render(hint) + "\n" + strings.Join(sug, "\n") + "\n\n" +
				sKey.Render("⏎") + " usar    " + sKey.Render("Tab") + " completar    " + sKey.Render("↑↓") + " elegir    " + sKey.Render("esc") + " cancelar")
	}
	return box
}

func helpText() string {
	k := func(a, b string) string { return sKey.Width(12).Render(a) + sText.Render(b) }
	return strings.Join([]string{
		sLogo.Render("◆ AgentDeck") + sMuted.Render("  — todos tus agentes, sin permisos, en un sitio"),
		"",
		sBold.Render("General"),
		k("1-4 / Tab", "cambiar de pestaña"),
		k("d", "carpeta de trabajo (Tab completa, ↑↓ recientes)"),
		k("m", "dónde abrir: ventana · pestaña · panel dividido · aquí"),
		k("o / R", "editar config.json / recargarla"),
		k("A", "admin global (activado por defecto)"),
		k("ratón", "clic selecciona · doble clic abre/restaura/activa"),
		k("", "clic en pestañas, chips de arriba y atajos de abajo"),
		"",
		sBold.Render("Lanzar"),
		k("⏎ c r", "nueva · continuar última · selector de la herramienta"),
		k("← →", "cambiar la cuenta activa de esa herramienta"),
		k("i  !", "login de la cuenta activa · alternar admin"),
		"",
		sBold.Render("Sesiones"),
		k("/  t", "buscar · filtrar por herramienta"),
		k("⏎  p", "restaurar (en su carpeta y cuenta) · cambiar perfil"),
		k("e  y", "abrir su carpeta · copiar id"),
		"",
		sBold.Render("Ventanas"),
		k("⏎ x n z", "traer · cerrar · minimizar · maximizar"),
		k("⇧+flechas", "mitades (izquierda, derecha, arriba, abajo)"),
		k("Ctrl/Alt", "+flechas: mover / cambiar tamaño"),
		k("t  c", "mosaico · cascada con todas las de AgentDeck"),
		"",
		sBold.Render("Cuentas"),
		k("⏎ n i", "activar · crear y loguear · volver a loguear"),
		k("x  e", "quitar de la lista · abrir carpeta"),
		"",
		sDim.Render("Siempre se lanza con: claude y Gemini (agy) --dangerously-skip-permissions,"),
		sDim.Render("codex --yolo, kimi --auto, opencode permission=allow."),
		sDim.Render("Config: " + configPath()),
	}, "\n")
}

// ---------------------------------------------------------------- helpers

func clamp(v, lo, hi int) int {
	if hi < lo {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func trunc(s string, w int) string {
	if w <= 1 {
		return ""
	}
	s = strings.ReplaceAll(s, "\n", " ")
	return ansi.Truncate(s, w, "…")
}

func wrap(s string, w int) string {
	if w < 10 {
		return s
	}
	return ansi.Wordwrap(s, w, "")
}

func shortPath(p string) string {
	if p == "" {
		return "—"
	}
	h := home()
	if strings.HasPrefix(strings.ToLower(p), strings.ToLower(h)) {
		p = "~" + p[len(h):]
	}
	return p
}

func relTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < time.Minute:
		return "ahora"
	case d < time.Hour:
		return fmt.Sprintf("%d min", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	case d < 48*time.Hour:
		return "ayer"
	case d < 30*24*time.Hour:
		return fmt.Sprintf("%d d", int(d.Hours()/24))
	default:
		return t.Format("02/01/06")
	}
}
