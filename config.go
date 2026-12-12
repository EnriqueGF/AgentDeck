package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Preset is one launchable entry: a tool plus its provider, model and extras.
// Secrets never live here: EnvFromUser copies Windows user variables at launch.
type Preset struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Tool          string            `json:"tool"`
	Desc          string            `json:"desc,omitempty"`
	Args          []string          `json:"args,omitempty"`
	Env           map[string]string `json:"env,omitempty"`
	EnvFromUser   []string          `json:"env_from_user,omitempty"`
	UnsetEnv      []string          `json:"unset_env,omitempty"`
	Pre           []string          `json:"pre,omitempty"` // PowerShell lines run before the tool
	Admin         bool              `json:"admin,omitempty"`
	NoYolo        bool              `json:"no_yolo,omitempty"`
	IgnoreAccount bool              `json:"ignore_account,omitempty"` // API-key presets: always the default home
	Provider      string            `json:"provider,omitempty"`       // codex model_provider, to map sessions back
}

type Account struct {
	Tool string `json:"tool"`
	Name string `json:"name"`
	Home string `json:"home"` // "" = the tool's default account
}

type Config struct {
	Presets    []Preset          `json:"presets"`
	Accounts   []Account         `json:"accounts"`
	Active     map[string]string `json:"active"` // tool -> account name
	Mode       string            `json:"mode"`   // window | tab | split | here
	Cwd        string            `json:"cwd"`
	RecentDirs []string          `json:"recent_dirs"`
	Bins       map[string]string `json:"bins,omitempty"` // tool -> binary override
	Hidden     []string          `json:"hidden,omitempty"` // account folders he removed from the list
	// NoAdmin turns off the default: every terminal opens elevated.
	NoAdmin bool `json:"no_admin,omitempty"`
	Version int  `json:"version"`
}

const configVersion = 2

// migrate updates configs saved by older versions.
func (c *Config) migrate() {
	if c.Version < 2 {
		// v2: "Gemini" is Antigravity (agy), not the npm gemini CLI.
		out := c.Presets[:0]
		for _, p := range c.Presets {
			if p.ID == "gemini" && p.Tool == "gemini" {
				continue
			}
			if p.ID == "agy" && p.Name == "Antigravity (agy)" {
				p.Name = "Gemini (agy)"
				p.Desc = "Antigravity · agy --dangerously-skip-permissions, con la cuenta activa"
			}
			out = append(out, p)
		}
		c.Presets = out
	}
	c.Version = configVersion
}

func (c *Config) toolHasPreset(tool string) bool {
	for _, p := range c.Presets {
		if p.Tool == tool {
			return true
		}
	}
	return false
}

const defaultAccount = "principal"

func home() string {
	h, _ := os.UserHomeDir()
	return h
}

func expand(p string) string {
	if p == "~" {
		return home()
	}
	if strings.HasPrefix(p, "~/") || strings.HasPrefix(p, `~\`) {
		return filepath.Join(home(), p[2:])
	}
	return p
}

func deckDir() string { return filepath.Join(home(), ".agentdeck") }
func configPath() string { return filepath.Join(deckDir(), "config.json") }

func defaultPresets() []Preset {
	return []Preset{
		{ID: "claude", Name: "Claude", Tool: "claude", Desc: "Anthropic, con la cuenta activa"},
		{ID: "claude-glm", Name: "Claude · GLM 5.3 (Admin)", Tool: "claude",
			Desc: "Experiential Labs · glm-5.3-flash-abliterated · como administrador",
			Args: []string{"--settings", `{"model":"glm-5.3-flash-abliterated"}`, "--model", "glm-5.3-flash-abliterated"},
			Env: map[string]string{
				"ANTHROPIC_BASE_URL":                         "https://api.experientiallabs.ai",
				"ANTHROPIC_MODEL":                            "glm-5.3-flash-abliterated",
				"ANTHROPIC_DEFAULT_OPUS_MODEL":               "glm-5.3-flash-abliterated",
				"ANTHROPIC_DEFAULT_SONNET_MODEL":             "glm-5.3-flash-abliterated",
				"ANTHROPIC_DEFAULT_HAIKU_MODEL":              "glm-5.3-flash-abliterated",
				"CLAUDE_CODE_ENABLE_GATEWAY_MODEL_DISCOVERY": "1",
				"CLAUDE_CODE_MAX_CONTEXT_TOKENS":             "900000",
			},
			EnvFromUser:   []string{"EXPLABS_API_KEY=>ANTHROPIC_API_KEY"},
			UnsetEnv:      []string{"ANTHROPIC_AUTH_TOKEN", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"},
			Admin:         true,
			IgnoreAccount: true},
		{ID: "codex", Name: "Codex", Tool: "codex", Desc: "OpenAI, con la cuenta activa", Provider: "openai"},
		{ID: "codex-neuralwatt", Name: "Codex · NeuralWatt Kimi K3.1", Tool: "codex",
			Desc: "Perfil neuralwatt · kimi-k3.1-pro", Args: []string{"--profile", "neuralwatt", "--no-daemon"},
			EnvFromUser: []string{"NEURALWATT_API_KEY"}, IgnoreAccount: true, Provider: "neuralwatt"},
		{ID: "codex-silk", Name: "Codex · Silk Compute", Tool: "codex",
			Desc: "Perfil silk · qwen4-35b-a3b-uncensored", Args: []string{"--profile", "silk"},
			EnvFromUser: []string{"SILK_API_KEY"}, IgnoreAccount: true, Provider: "silkcompute"},
		{ID: "codex-qwen4", Name: "Codex · Qwen4 Local", Tool: "codex",
			Desc: "Arranca el servidor llama local (IQ4, puerto 8085) y abre Codex",
			Args: []string{"--profile", "qwen4-local"},
			Env:  map[string]string{"QWEN4_LOCAL_API_KEY": "sk-local-qwen4"},
			UnsetEnv: []string{"SILK_API_KEY", "OPENAI_API_KEY"},
			Pre:      []string{`& 'D:\AI\llama-qwen4\start-qwen4-server.ps1' -Port 8085 -Preset iq4`},
			IgnoreAccount: true, Provider: "qwen4local"},
		{ID: "kimi", Name: "Kimi Code", Tool: "kimi", Desc: "Modo Never Ask (--auto), con la cuenta activa"},
		{ID: "agy", Name: "Gemini (agy)", Tool: "agy", Desc: "Antigravity · agy --dangerously-skip-permissions, con la cuenta activa"},
		{ID: "opencode", Name: "OpenCode", Tool: "opencode", Desc: "permission=allow, con la cuenta activa"},
	}
}

func loadConfig() *Config {
	c := &Config{}
	if b, err := os.ReadFile(configPath()); err == nil {
		_ = json.Unmarshal(b, c)
	}
	if len(c.Presets) == 0 {
		c.Presets = defaultPresets()
		c.Version = configVersion
	}
	c.migrate()
	if c.Active == nil {
		c.Active = map[string]string{}
	}
	if c.Mode == "" {
		c.Mode = "window"
	}
	if c.Cwd == "" {
		c.Cwd = home()
	}
	c.ensureAccounts()
	return c
}

func (c *Config) save() error {
	_ = os.MkdirAll(deckDir(), 0o755)
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	tmp := configPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, configPath())
}

// ensureAccounts adds the default account of every tool and picks up account
// folders that already exist on disk (e.g. ~/.claude-work).
func (c *Config) ensureAccounts() {
	has := map[string]bool{}
	homes := map[string]bool{}
	for _, h := range c.Hidden {
		homes[strings.ToLower(filepath.Clean(expand(h)))] = true
	}
	for _, a := range c.Accounts {
		has[a.Tool+"/"+a.Name] = true
		homes[strings.ToLower(filepath.Clean(expand(a.Home)))] = true
	}
	add := func(a Account) {
		key := a.Tool + "/" + a.Name
		h := strings.ToLower(filepath.Clean(expand(a.Home)))
		if has[key] || (a.Home != "" && homes[h]) {
			return
		}
		has[key] = true
		homes[h] = true
		c.Accounts = append(c.Accounts, a)
	}
	for _, t := range tools {
		add(Account{Tool: t.ID, Name: defaultAccount})
	}
	entries, _ := os.ReadDir(home())
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		n := e.Name()
		full := filepath.Join(home(), n)
		switch {
		case strings.HasPrefix(n, ".claude-") && (exists(filepath.Join(full, ".credentials.json")) || exists(filepath.Join(full, ".claude.json"))):
			add(Account{Tool: "claude", Name: strings.TrimPrefix(n, ".claude-"), Home: "~/" + n})
		case strings.HasPrefix(n, ".codex-") && exists(filepath.Join(full, "auth.json")):
			add(Account{Tool: "codex", Name: strings.TrimPrefix(n, ".codex-"), Home: "~/" + n})
		case strings.HasPrefix(n, ".kimi-code-") && exists(filepath.Join(full, "credentials")):
			add(Account{Tool: "kimi", Name: strings.TrimPrefix(n, ".kimi-code-"), Home: "~/" + n})
		}
	}
	for _, t := range []string{"gemini", "agy", "opencode"} {
		dir := filepath.Join(deckDir(), "accounts", t)
		sub, _ := os.ReadDir(dir)
		for _, e := range sub {
			if e.IsDir() {
				add(Account{Tool: t, Name: e.Name(), Home: "~/.agentdeck/accounts/" + t + "/" + e.Name()})
			}
		}
	}
	// Only tools he has a profile for show up in the account list.
	kept := c.Accounts[:0]
	for _, a := range c.Accounts {
		if c.toolHasPreset(a.Tool) {
			kept = append(kept, a)
		}
	}
	c.Accounts = kept
	sort.SliceStable(c.Accounts, func(i, j int) bool {
		return toolIndex(c.Accounts[i].Tool) < toolIndex(c.Accounts[j].Tool)
	})
}

func toolIndex(id string) int {
	for i, t := range tools {
		if t.ID == id {
			return i
		}
	}
	return len(tools)
}

func (c *Config) accountsFor(tool string) []Account {
	var out []Account
	for _, a := range c.Accounts {
		if a.Tool == tool {
			out = append(out, a)
		}
	}
	return out
}

func (c *Config) activeAccount(tool string) Account {
	name := c.Active[tool]
	accs := c.accountsFor(tool)
	for _, a := range accs {
		if a.Name == name {
			return a
		}
	}
	if len(accs) > 0 {
		return accs[0]
	}
	return Account{Tool: tool, Name: defaultAccount}
}

func (c *Config) cycleAccount(tool string, dir int) {
	accs := c.accountsFor(tool)
	if len(accs) < 2 {
		return
	}
	cur := c.activeAccount(tool)
	i := 0
	for k, a := range accs {
		if a.Name == cur.Name {
			i = k
		}
	}
	i = (i + dir + len(accs)) % len(accs)
	c.Active[tool] = accs[i].Name
}

func (c *Config) addRecentDir(d string) {
	d = filepath.Clean(d)
	out := []string{d}
	for _, r := range c.RecentDirs {
		if !strings.EqualFold(r, d) {
			out = append(out, r)
		}
	}
	if len(out) > 15 {
		out = out[:15]
	}
	c.RecentDirs = out
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// accountHome is the directory that holds the account's files.
func accountHome(t *Tool, a Account) string {
	if a.Home == "" {
		return expand(t.DefaultHome)
	}
	return expand(a.Home)
}
