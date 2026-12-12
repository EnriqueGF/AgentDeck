package main

// Tool describes one agent CLI: how to find it, which flags remove every
// permission prompt, and how its accounts are isolated from each other.
type Tool struct {
	ID    string
	Name  string
	Color string
	Glyph string

	Bin      string   // command name or absolute path
	BinPaths []string // well-known install paths tried before PATH
	Yolo     []string // flags that skip all permission prompts
	YoloEnv  map[string]string

	// Account isolation. Each account is a directory; HomeEnv points the tool at it.
	// The default account sets nothing and uses the tool's native location.
	HomeEnv      []string // env vars set to the account directory
	HomeSubdir   string   // extra path joined to the account dir for HomeEnv (e.g. opencode data dir)
	DefaultHome  string   // where the default account lives (for status / sessions)
	NewHome      string   // template for new accounts, %s = account name
	SeedFiles    []string // copied from the default home on creation, if missing
	SyncFiles    []string // copied from the default home before every launch (globs)
	SyncSubdir   string   // relative dir inside the account home that receives seed/sync files

	ContinueArgs []string // continue the last session
	PickArgs     []string // open the tool's own session picker (nil = none)
	ResumeArgs   []string // resume a known session id ({id})
	LoginArgs    []string // log a fresh account in
	LoginHint    string
}

var tools = []Tool{
	{
		ID: "claude", Name: "Claude Code", Color: "#D97757", Glyph: "✳",
		Bin: "claude", BinPaths: []string{"~/.local/bin/claude.exe"},
		Yolo:        []string{"--dangerously-skip-permissions"},
		HomeEnv:     []string{"CLAUDE_CONFIG_DIR"},
		DefaultHome: "~/.claude",
		NewHome:     "~/.claude-%s",
		SeedFiles:   []string{"settings.json", "CLAUDE.md", "keybindings.json", "skills", "agents", "commands"},
		ContinueArgs: []string{"--continue"},
		PickArgs:     []string{"--resume"},
		ResumeArgs:   []string{"--resume", "{id}"},
		LoginArgs:    []string{"auth", "login"},
	},
	{
		ID: "codex", Name: "Codex", Color: "#10A37F", Glyph: "◎",
		Bin: "codex", BinPaths: []string{"~/AppData/Local/Programs/OpenAI/Codex/bin/codex.exe"},
		Yolo:        []string{"--yolo"},
		HomeEnv:     []string{"CODEX_HOME"},
		DefaultHome: "~/.codex",
		NewHome:     "~/.codex-%s",
		SeedFiles:   []string{"AGENTS.md", "hooks.json", "rules"},
		SyncFiles:   []string{"config.toml", "*.config.toml"},
		ContinueArgs: []string{"resume", "--last"},
		PickArgs:     []string{"resume", "--all"},
		ResumeArgs:   []string{"resume", "{id}"},
		LoginArgs:    []string{"login"},
	},
	{
		ID: "kimi", Name: "Kimi Code", Color: "#8B7CF6", Glyph: "◐",
		Bin: "kimi", BinPaths: []string{"~/.kimi-code/bin/kimi.exe"},
		Yolo:        []string{"--auto"},
		HomeEnv:     []string{"KIMI_CODE_HOME"},
		DefaultHome: "~/.kimi-code",
		NewHome:     "~/.kimi-code-%s",
		SeedFiles:   []string{"tui.toml"},
		ContinueArgs: []string{"--continue"},
		PickArgs:     []string{"--session"},
		ResumeArgs:   []string{"--session", "{id}"},
		LoginArgs:    []string{"login"},
	},
	{
		ID: "gemini", Name: "Gemini CLI (npm)", Color: "#7FA8F8", Glyph: "✧",
		Bin: "gemini", BinPaths: []string{"~/AppData/Roaming/npm/gemini.cmd"},
		Yolo:        []string{"--yolo"},
		HomeEnv:     []string{"GEMINI_CLI_HOME"},
		DefaultHome: "~",
		NewHome:     "~/.agentdeck/accounts/gemini/%s",
		SeedFiles:   []string{"settings.json", "GEMINI.md", "trustedFolders.json"},
		SyncSubdir:  ".gemini",
		ContinueArgs: []string{"--resume", "latest"},
		LoginHint:    "Gemini pide el login al arrancar: elige 'Login with Google'.",
	},
	{
		ID: "agy", Name: "Gemini · Antigravity", Color: "#4C8DF6", Glyph: "✦",
		Bin: "agy", BinPaths: []string{"~/AppData/Local/agy/bin/agy.exe"},
		Yolo:        []string{"--dangerously-skip-permissions"},
		HomeEnv:     []string{"USERPROFILE", "HOME"},
		DefaultHome: "~",
		NewHome:     "~/.agentdeck/accounts/agy/%s",
		ContinueArgs: []string{"--continue"},
		LoginArgs:    []string{"login"},
	},
	{
		ID: "opencode", Name: "OpenCode", Color: "#A0A4AE", Glyph: "◇",
		Bin: "opencode", BinPaths: []string{"~/AppData/Roaming/npm/opencode.cmd"},
		YoloEnv:     map[string]string{"OPENCODE_CONFIG_CONTENT": `{"permission":"allow"}`},
		HomeEnv:     []string{"XDG_DATA_HOME"},
		HomeSubdir:  "data",
		DefaultHome: "~/.local/share",
		NewHome:     "~/.agentdeck/accounts/opencode/%s",
		ContinueArgs: []string{"--continue"},
		ResumeArgs:   []string{"--session", "{id}"},
		LoginArgs:    []string{"auth", "login"},
	},
}

func toolByID(id string) *Tool {
	for i := range tools {
		if tools[i].ID == id {
			return &tools[i]
		}
	}
	return nil
}
