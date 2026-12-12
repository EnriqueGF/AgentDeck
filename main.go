package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func hasArg(name string) bool {
	for _, a := range os.Args[1:] {
		if a == name {
			return true
		}
	}
	return false
}

func positional() []string {
	var out []string
	for _, a := range os.Args[1:] {
		if !strings.HasPrefix(a, "--") {
			out = append(out, a)
		}
	}
	return out
}

func copyClipboard(s string) error {
	cmd := exec.Command("clip.exe")
	cmd.Stdin = strings.NewReader(s)
	return cmd.Run()
}

func main() {
	enableDPIAwareness()
	cfg := loadConfig()
	_ = cfg.save()
	cleanOldScripts()

	args := positional()
	if len(args) > 0 {
		os.Exit(runCLI(cfg, args))
	}

	if !cfg.NoAdmin && !isElevated() && !hasArg("--elevated") && !hasArg("--no-elevate") {
		if err := relaunchElevated(); err == nil {
			return
		}
		// UAC refused: keep going without elevation; launches will ask per terminal.
	}

	p := tea.NewProgram(newModel(cfg), tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

// runCLI: `agentdeck list` and `agentdeck run <perfil> [nueva|continuar|elegir]`,
// handy for desktop shortcuts that skip the menu.
func runCLI(cfg *Config, args []string) int {
	switch args[0] {
	case "list", "ls":
		for _, p := range cfg.Presets {
			fmt.Printf("%-18s %-10s %s\n", p.ID, p.Tool, p.Name)
		}
		return 0
	case "doctor":
		fmt.Println("elevado:", isElevated(), " wt:", wtPath(), " shell:", pwshPath())
		for _, t := range tools {
			b := resolveBin(cfg, &t)
			fmt.Printf("\n%s %s  bin=%s (existe=%v)\n", t.Glyph, t.Name, b, exists(b))
			for _, a := range cfg.accountsFor(t.ID) {
				st := accountStatus(toolByID(t.ID), a)
				fmt.Printf("   %-14s login=%-5v %-30s %s\n", a.Name, st.LoggedIn, st.Identity, accountHome(&t, a))
			}
		}
		ss := scanAllSessions(cfg)
		count := map[string]int{}
		for _, s := range ss {
			count[s.Tool+"/"+s.Account.Name]++
		}
		fmt.Println("\nsesiones:", len(ss), count)
		for i, s := range ss {
			if i >= 8 {
				break
			}
			fmt.Printf("  %-6s %-10s %-7s %-22.22s %-40.40s\n", s.Tool, s.Account.Name, relTime(s.Updated), s.Model, s.Title)
		}
		if len(args) > 1 {
			for _, p := range cfg.Presets {
				if p.ID == args[1] {
					r := LaunchReq{Preset: p, Account: cfg.activeAccount(p.Tool), Kind: LaunchNew, Cwd: home(), Title: p.Name}
					s, _ := buildScript(cfg, r)
					b, _ := os.ReadFile(s)
					fmt.Println("\n---", s, "\n"+string(b))
				}
			}
		}
		return 0
	case "run":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "uso: agentdeck run <perfil> [nueva|continuar|elegir]")
			return 2
		}
		var p *Preset
		for i := range cfg.Presets {
			if strings.EqualFold(cfg.Presets[i].ID, args[1]) {
				p = &cfg.Presets[i]
			}
		}
		if p == nil {
			fmt.Fprintln(os.Stderr, "perfil desconocido:", args[1], "— mira `agentdeck list`")
			return 2
		}
		kind := LaunchNew
		if len(args) > 2 {
			switch args[2] {
			case "continuar", "continue", "c":
				kind = LaunchContinue
			case "elegir", "pick", "r":
				kind = LaunchPick
			}
		}
		cwd, _ := os.Getwd()
		r := LaunchReq{Preset: *p, Account: cfg.activeAccount(p.Tool), Kind: kind, Cwd: cwd,
			Mode: "window", Admin: !cfg.NoAdmin || p.Admin, Title: titleMark + p.Name}
		script, err := buildScript(cfg, r)
		if err == nil {
			err = launchExternal(script, r)
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			return 1
		}
		return 0
	}
	fmt.Fprintln(os.Stderr, "comandos: list, run <perfil> [nueva|continuar|elegir]  (sin argumentos abre el menú)")
	return 2
}
