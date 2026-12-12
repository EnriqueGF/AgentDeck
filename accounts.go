package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"
	"strings"
)

type AccountStatus struct {
	LoggedIn bool
	Unknown  bool
	Identity string // email or plan, when the files say it
}

// accountStatus reads the account's credential files without touching any token.
func accountStatus(t *Tool, a Account) AccountStatus {
	h := accountHome(t, a)
	switch t.ID {
	case "claude":
		st := AccountStatus{LoggedIn: exists(filepath.Join(h, ".credentials.json"))}
		cj := filepath.Join(h, ".claude.json")
		if a.Home == "" {
			cj = filepath.Join(home(), ".claude.json")
		}
		var v struct {
			OAuth struct {
				Email string `json:"emailAddress"`
				Org   string `json:"organizationName"`
			} `json:"oauthAccount"`
		}
		if readJSONPrefix(cj, &v) == nil && v.OAuth.Email != "" {
			st.Identity = v.OAuth.Email
			st.LoggedIn = true
		}
		return st
	case "codex":
		var v struct {
			Mode   string `json:"auth_mode"`
			Key    string `json:"OPENAI_API_KEY"`
			Tokens struct {
				ID string `json:"id_token"`
			} `json:"tokens"`
		}
		if err := readJSONPrefix(filepath.Join(h, "auth.json"), &v); err != nil {
			return AccountStatus{}
		}
		st := AccountStatus{LoggedIn: true}
		if email := jwtEmail(v.Tokens.ID); email != "" {
			st.Identity = email
		} else if v.Key != "" {
			st.Identity = "API key"
		}
		return st
	case "kimi":
		entries, _ := os.ReadDir(filepath.Join(h, "credentials"))
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".json") {
				return AccountStatus{LoggedIn: true, Identity: kimiIdentity(filepath.Join(h, "credentials", e.Name()))}
			}
		}
		return AccountStatus{}
	case "gemini":
		g := filepath.Join(h, ".gemini")
		st := AccountStatus{LoggedIn: exists(filepath.Join(g, "oauth_creds.json"))}
		var v struct {
			Active string `json:"active"`
		}
		if readJSONPrefix(filepath.Join(g, "google_accounts.json"), &v) == nil {
			st.Identity = v.Active
		}
		return st
	case "agy":
		// agy keeps its token outside plain files; its log names the signed-in account.
		logs, _ := filepath.Glob(filepath.Join(h, ".gemini", "antigravity-cli", "log", "*.log"))
		sort.Slice(logs, func(i, j int) bool { return modTime(logs[i]).After(modTime(logs[j])) })
		for i, p := range logs {
			if i >= 6 {
				break
			}
			if m := agyAuthRe.FindAllSubmatch(readTail(p, 2<<20), -1); len(m) > 0 {
				return AccountStatus{LoggedIn: true, Identity: string(m[len(m)-1][1])}
			}
		}
		return AccountStatus{Unknown: true}
	case "opencode":
		p := filepath.Join(h, "opencode", "auth.json")
		if a.Home != "" {
			p = filepath.Join(h, t.HomeSubdir, "opencode", "auth.json")
		}
		var v map[string]any
		if readJSONPrefix(p, &v) == nil && len(v) > 0 {
			keys := make([]string, 0, len(v))
			for k := range v {
				keys = append(keys, k)
			}
			return AccountStatus{LoggedIn: true, Identity: strings.Join(keys, ", ")}
		}
		return AccountStatus{}
	}
	return AccountStatus{Unknown: true}
}

var agyAuthRe = regexp.MustCompile(`authenticated successfully as (\S+@\S+)`)

func modTime(p string) time.Time {
	if fi, err := os.Stat(p); err == nil {
		return fi.ModTime()
	}
	return time.Time{}
}

var emailRe =regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)

func kimiIdentity(p string) string {
	b, _ := readHead(p, 64<<10)
	return emailRe.FindString(string(b))
}

func jwtEmail(tok string) string {
	parts := strings.Split(tok, ".")
	if len(parts) < 2 {
		return ""
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var v struct {
		Email string `json:"email"`
	}
	_ = json.Unmarshal(raw, &v)
	return v.Email
}

func readHead(p string, n int64) ([]byte, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, n))
}

func readJSONPrefix(p string, v any) error {
	b, err := readHead(p, 8<<20)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9._\-]{1,40}$`)

// createAccount makes the folder for a new account and seeds it with the
// default account's settings, so the new login keeps his config.
func (c *Config) createAccount(toolID, name string) (Account, error) {
	t := toolByID(toolID)
	name = strings.TrimSpace(name)
	if !nameRe.MatchString(name) {
		return Account{}, fmt.Errorf("nombre no válido: usa letras, números, punto, guion")
	}
	for _, a := range c.accountsFor(toolID) {
		if strings.EqualFold(a.Name, name) {
			return Account{}, fmt.Errorf("ya existe la cuenta %q en %s", name, t.Name)
		}
	}
	a := Account{Tool: toolID, Name: name, Home: strings.ReplaceAll(fmt.Sprintf(t.NewHome, name), `\`, "/")}
	dir := accountHome(t, a)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Account{}, err
	}
	hidden := c.Hidden[:0]
	for _, h := range c.Hidden {
		if !strings.EqualFold(filepath.Clean(expand(h)), filepath.Clean(dir)) {
			hidden = append(hidden, h)
		}
	}
	c.Hidden = hidden
	seedAccount(t, a, t.SeedFiles, false)
	seedAccount(t, a, t.SyncFiles, true)
	c.Accounts = append(c.Accounts, a)
	c.ensureAccounts()
	return a, nil
}

// seedAccount copies files (globs) from the default home into the account.
func seedAccount(t *Tool, a Account, patterns []string, overwrite bool) {
	if a.Home == "" || len(patterns) == 0 {
		return
	}
	src := filepath.Join(expand(t.DefaultHome), t.SyncSubdir)
	dst := filepath.Join(accountHome(t, a), t.SyncSubdir)
	_ = os.MkdirAll(dst, 0o755)
	for _, pat := range patterns {
		matches, _ := filepath.Glob(filepath.Join(src, pat))
		for _, m := range matches {
			target := filepath.Join(dst, filepath.Base(m))
			if !overwrite && exists(target) {
				continue
			}
			_ = copyTree(m, target)
		}
	}
}

func copyTree(src, dst string) error {
	fi, err := os.Stat(src)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return copyFile(src, dst)
	}
	return filepath.Walk(src, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		rel, _ := filepath.Rel(src, p)
		out := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(out, 0o755)
		}
		return copyFile(p, out)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	_ = os.MkdirAll(filepath.Dir(dst), 0o755)
	tmp := dst + ".deck-tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	out.Close()
	return os.Rename(tmp, dst)
}

// removeAccount forgets the account; its folder stays on disk.
func (c *Config) removeAccount(a Account) {
	out := c.Accounts[:0]
	for _, x := range c.Accounts {
		if !(x.Tool == a.Tool && x.Name == a.Name) {
			out = append(out, x)
		}
	}
	c.Accounts = out
	if a.Home != "" {
		c.Hidden = append(c.Hidden, a.Home)
	}
	if c.Active[a.Tool] == a.Name {
		delete(c.Active, a.Tool)
	}
}
