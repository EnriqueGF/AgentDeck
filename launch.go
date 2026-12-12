package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

type LaunchKind int

const (
	LaunchNew LaunchKind = iota
	LaunchContinue
	LaunchPick
	LaunchResume
	LaunchLogin
)

type LaunchReq struct {
	Preset  Preset
	Account Account
	Kind    LaunchKind
	Session string // for LaunchResume
	Cwd     string
	Mode    string // window | tab | split | here
	Admin   bool
	Title   string
}

func resolveBin(c *Config, t *Tool) string {
	if b := c.Bins[t.ID]; b != "" {
		return expand(b)
	}
	for _, p := range t.BinPaths {
		if exists(expand(p)) {
			return expand(p)
		}
	}
	if p, err := exec.LookPath(t.Bin); err == nil {
		return p
	}
	return t.Bin
}

func pwshPath() string {
	p := `C:\Program Files\PowerShell\7\pwsh.exe`
	if exists(p) {
		return p
	}
	if lp, err := exec.LookPath("pwsh"); err == nil {
		return lp
	}
	return "powershell.exe"
}

func wtPath() string {
	p := filepath.Join(os.Getenv("LOCALAPPDATA"), `Microsoft\WindowsApps\wt.exe`)
	if exists(p) {
		return p
	}
	if lp, err := exec.LookPath("wt"); err == nil {
		return lp
	}
	return ""
}

const deckWindow = "agentdeck"

func psq(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// toolArgs builds the argument list for the tool, yolo flags always included.
func toolArgs(r LaunchReq, t *Tool) []string {
	var args []string
	if r.Kind == LaunchLogin {
		return append(args, t.LoginArgs...)
	}
	args = append(args, r.Preset.Args...)
	if !r.Preset.NoYolo {
		args = append(args, t.Yolo...)
	}
	switch r.Kind {
	case LaunchContinue:
		args = append(args, t.ContinueArgs...)
	case LaunchPick:
		args = append(args, t.PickArgs...)
	case LaunchResume:
		for _, a := range t.ResumeArgs {
			args = append(args, strings.ReplaceAll(a, "{id}", r.Session))
		}
	}
	return args
}

func commandPreview(c *Config, r LaunchReq) string {
	t := toolByID(r.Preset.Tool)
	parts := []string{t.Bin}
	for _, a := range toolArgs(r, t) {
		if strings.ContainsAny(a, " \"{") {
			a = "'" + a + "'"
		}
		parts = append(parts, a)
	}
	return strings.Join(parts, " ")
}

// buildScript writes a one-shot PowerShell launcher. Secrets are read from the
// user's environment inside the script, so no key is ever written to disk.
func buildScript(c *Config, r LaunchReq) (string, error) {
	t := toolByID(r.Preset.Tool)
	var b strings.Builder
	w := func(f string, a ...any) { fmt.Fprintf(&b, f+"\n", a...) }
	w("$ErrorActionPreference = 'Continue'")
	w("$Host.UI.RawUI.WindowTitle = %s", psq(r.Title))
	accLabel := r.Account.Name
	if r.Preset.IgnoreAccount && r.Kind != LaunchResume && r.Kind != LaunchLogin {
		accLabel = "API key"
	}
	w("Write-Host ''")
	w("Write-Host %s -ForegroundColor Magenta -NoNewline", psq("  ◆ AgentDeck  "))
	w("Write-Host %s -ForegroundColor Cyan", psq(r.Preset.Name+"  ·  "+accLabel))
	w("Write-Host ''")

	useAccount := !(r.Preset.IgnoreAccount && r.Kind != LaunchResume && r.Kind != LaunchLogin)
	if useAccount && r.Account.Home != "" {
		dir := accountHome(t, r.Account)
		envDir := filepath.Join(dir, t.HomeSubdir)
		_ = os.MkdirAll(envDir, 0o755)
		seedAccount(t, r.Account, t.SyncFiles, true)
		for _, e := range t.HomeEnv {
			w("$env:%s = %s", e, psq(envDir))
		}
	}
	if r.Kind != LaunchLogin {
		for k, v := range t.YoloEnv {
			w("$env:%s = %s", k, psq(v))
		}
		for k, v := range r.Preset.Env {
			w("$env:%s = %s", k, psq(v))
		}
		for _, spec := range r.Preset.EnvFromUser {
			src, dst := spec, spec
			if i := strings.Index(spec, "=>"); i > 0 {
				src, dst = spec[:i], spec[i+2:]
			}
			w("$env:%s = [Environment]::GetEnvironmentVariable(%s, 'User')", dst, psq(src))
			w("if (-not $env:%s) { Write-Host %s -ForegroundColor Red }", dst, psq("Falta la variable de usuario "+src))
		}
		for _, k := range r.Preset.UnsetEnv {
			w("Remove-Item Env:%s -ErrorAction SilentlyContinue", k)
		}
	}
	w("Set-Location -LiteralPath %s", psq(r.Cwd))
	if r.Kind != LaunchLogin {
		for _, line := range r.Preset.Pre {
			w("%s", line)
		}
	}
	if r.Kind == LaunchLogin && t.LoginHint != "" {
		w("Write-Host %s -ForegroundColor Yellow", psq(t.LoginHint))
	}
	quoted := []string{}
	for _, a := range toolArgs(r, t) {
		quoted = append(quoted, psq(a))
	}
	w("$deckArgs = @(%s)", strings.Join(quoted, ", "))
	w("& %s @deckArgs", psq(resolveBin(c, t)))
	w("if ($LASTEXITCODE) { Write-Host (\"`n  salió con código \" + $LASTEXITCODE) -ForegroundColor DarkGray }")

	dir := filepath.Join(deckDir(), "run")
	_ = os.MkdirAll(dir, 0o755)
	name := fmt.Sprintf("%s-%s.ps1", time.Now().Format("20060102-150405.000"), r.Preset.ID)
	p := filepath.Join(dir, strings.ReplaceAll(name, ":", ""))
	// UTF-8 BOM so Windows PowerShell 5 also reads the accents right.
	if err := os.WriteFile(p, append([]byte{0xEF, 0xBB, 0xBF}, []byte(b.String())...), 0o644); err != nil {
		return "", err
	}
	return p, nil
}

func cleanOldScripts() {
	dir := filepath.Join(deckDir(), "run")
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 48*time.Hour {
			os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func sanitizeTitle(s string) string { return strings.NewReplacer(";", ",", `"`, "'").Replace(s) }

// launchExternal opens the script in Windows Terminal (window, tab or split).
// "here" is handled by the UI with tea.ExecProcess.
func launchExternal(script string, r LaunchReq) error {
	shell := pwshPath()
	wt := wtPath()
	title := sanitizeTitle(r.Title)
	if wt == "" {
		cmd := exec.Command(shell, "-NoLogo", "-NoExit", "-ExecutionPolicy", "Bypass", "-File", script)
		cmd.Dir = r.Cwd
		cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_CONSOLE}
		return cmd.Start()
	}
	var args []string
	switch r.Mode {
	// Tabs and splits all go to one dedicated window instead of whatever window
	// was used last; split-pane without -H/-V lets Terminal pick the long side.
	case "tab":
		args = []string{"-w", deckWindow, "new-tab"}
	case "split":
		args = []string{"-w", deckWindow, "split-pane"}
	default:
		args = []string{"-w", "new", "new-tab"}
	}
	needRunAs := r.Admin && !isElevated()
	if needRunAs {
		args = []string{"-w", "new", "new-tab"} // an elevated process cannot join a normal window
	}
	args = append(args, "--title", title, "--suppressApplicationTitle", "-d", r.Cwd,
		shell, "-NoLogo", "-NoExit", "-ExecutionPolicy", "Bypass", "-File", script)
	if needRunAs {
		return shellRunAs(wt, args, r.Cwd)
	}
	cmd := exec.Command(wt, args...)
	cmd.Dir = r.Cwd
	return cmd.Start()
}

func shellRunAs(exe string, args []string, dir string) error {
	quoted := make([]string, len(args))
	for i, a := range args {
		quoted[i] = syscall.EscapeArg(a)
	}
	verb, _ := windows.UTF16PtrFromString("runas")
	file, _ := windows.UTF16PtrFromString(exe)
	params, _ := windows.UTF16PtrFromString(strings.Join(quoted, " "))
	wd, _ := windows.UTF16PtrFromString(dir)
	return windows.ShellExecute(0, verb, file, params, wd, windows.SW_SHOWNORMAL)
}

func isElevated() bool {
	return windows.GetCurrentProcessToken().IsElevated()
}

// relaunchElevated restarts AgentDeck as administrator inside Windows Terminal,
// so every terminal it opens afterwards inherits the elevation (one UAC only).
func relaunchElevated() error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cwd, _ := os.Getwd()
	args := append([]string{exe}, os.Args[1:]...)
	args = append(args, "--elevated")
	if wt := wtPath(); wt != "" {
		return shellRunAs(wt, append([]string{"-w", "new", "--title", "AgentDeck", "-d", cwd}, args...), cwd)
	}
	return shellRunAs(exe, args[1:], cwd)
}

func hereCommand(script string, cwd string) *exec.Cmd {
	cmd := exec.Command(pwshPath(), "-NoLogo", "-ExecutionPolicy", "Bypass", "-File", script)
	cmd.Dir = cwd
	return cmd
}

func openPath(p string) {
	_ = exec.Command("explorer.exe", p).Start()
}

func openInEditor(p string) {
	if code, err := exec.LookPath("code"); err == nil {
		_ = exec.Command(code, p).Start()
		return
	}
	_ = exec.Command("notepad.exe", p).Start()
}
