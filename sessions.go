package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Session struct {
	Tool       string
	Account    Account
	ID         string
	Title      string
	Cwd        string
	LastPrompt string
	Provider   string
	Model      string
	Updated    time.Time
	Path       string
}

const perAccountLimit = 250

var modelKey = []byte(`"model":"`)

// lastModel returns the last model named in a chunk of a session log,
// without the provider prefix ("kimi-code/k3.1-pro" -> "k3.1-pro").
// It scans backwards, so it costs almost nothing on long sessions.
func lastModel(b []byte) string {
	for end := len(b); end > 0; {
		i := bytes.LastIndex(b[:end], modelKey)
		if i < 0 {
			return ""
		}
		end = i
		rest := b[i+len(modelKey):]
		j := bytes.IndexByte(rest, '"')
		if j < 2 || j > 80 || rest[0] == '<' {
			continue // "<synthetic>" and junk
		}
		name := string(rest[:j])
		if k := strings.LastIndex(name, "/"); k >= 0 {
			name = name[k+1:]
		}
		return name
	}
	return ""
}

func scanAllSessions(c *Config) []Session {
	var mu sync.Mutex
	var wg sync.WaitGroup
	var all []Session
	for _, a := range c.Accounts {
		t := toolByID(a.Tool)
		if t == nil {
			continue
		}
		var fn func(*Tool, Account) []Session
		switch a.Tool {
		case "claude":
			fn = scanClaude
		case "codex":
			fn = scanCodex
		case "kimi":
			fn = scanKimi
		default:
			continue
		}
		wg.Add(1)
		go func(t *Tool, a Account) {
			defer wg.Done()
			s := fn(t, a)
			mu.Lock()
			all = append(all, s...)
			mu.Unlock()
		}(t, a)
	}
	wg.Wait()
	sort.Slice(all, func(i, j int) bool { return all[i].Updated.After(all[j].Updated) })
	return all
}

type fileStat struct {
	path string
	mod  time.Time
}

func newestFiles(files []fileStat, n int) []fileStat {
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	if len(files) > n {
		files = files[:n]
	}
	return files
}

func readTail(p string, n int64) []byte {
	f, err := os.Open(p)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, _ := f.Stat()
	if st.Size() > n {
		f.Seek(st.Size()-n, io.SeekStart)
	}
	b, _ := io.ReadAll(f)
	return b
}

func eachLine(b []byte, fn func([]byte) bool) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	for sc.Scan() {
		if !fn(sc.Bytes()) {
			return
		}
	}
}

func cleanPrompt(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || strings.HasPrefix(s, "<") || strings.HasPrefix(s, "Caveat:") || strings.HasPrefix(s, "[Request interrupted") {
		return ""
	}
	s = strings.Join(strings.Fields(s), " ")
	return s
}

// ---------- Claude Code: <home>/projects/<dir>/<uuid>.jsonl ----------

type claudeLine struct {
	Type      string          `json:"type"`
	IsMeta    bool            `json:"isMeta"`
	Cwd       string          `json:"cwd"`
	SessionID string          `json:"sessionId"`
	AITitle   string          `json:"aiTitle"`
	Custom    string          `json:"customTitle"`
	Summary   string          `json:"summary"`
	Message   json.RawMessage `json:"message"`
}

func claudeText(raw json.RawMessage) string {
	var m struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	}
	if json.Unmarshal(raw, &m) != nil || m.Role != "user" {
		return ""
	}
	var s string
	if json.Unmarshal(m.Content, &s) == nil {
		return cleanPrompt(s)
	}
	var blocks []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if json.Unmarshal(m.Content, &blocks) == nil {
		for _, b := range blocks {
			if b.Type == "text" {
				if t := cleanPrompt(b.Text); t != "" {
					return t
				}
			}
		}
	}
	return ""
}

func scanClaude(t *Tool, a Account) []Session {
	root := filepath.Join(accountHome(t, a), "projects")
	var files []fileStat
	dirs, _ := os.ReadDir(root)
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		entries, _ := os.ReadDir(filepath.Join(root, d.Name()))
		for _, e := range entries {
			n := e.Name()
			if e.IsDir() || !strings.HasSuffix(n, ".jsonl") || strings.HasPrefix(n, "agent-") {
				continue
			}
			if info, err := e.Info(); err == nil && info.Size() > 0 {
				files = append(files, fileStat{filepath.Join(root, d.Name(), n), info.ModTime()})
			}
		}
	}
	var out []Session
	for _, f := range newestFiles(files, perAccountLimit) {
		s := Session{Tool: "claude", Account: a, Path: f.path, Updated: f.mod,
			ID: strings.TrimSuffix(filepath.Base(f.path), ".jsonl")}
		var firstPrompt, custom, ai, summary string
		parse := func(line []byte, head bool) {
			if !bytes.Contains(line, []byte(`"type"`)) {
				return
			}
			var l claudeLine
			if json.Unmarshal(line, &l) != nil {
				return
			}
			if s.Cwd == "" && l.Cwd != "" {
				s.Cwd = l.Cwd
			}
			switch {
			case l.Custom != "":
				custom = l.Custom
			case l.AITitle != "":
				ai = l.AITitle
			case l.Type == "summary" && l.Summary != "":
				summary = l.Summary
			case l.Type == "user" && !l.IsMeta:
				if p := claudeText(l.Message); p != "" {
					if firstPrompt == "" {
						firstPrompt = p
					}
					if !head {
						s.LastPrompt = p
					}
				}
			}
		}
		h, _ := readHead(f.path, 128<<10)
		eachLine(h, func(l []byte) bool { parse(l, true); return true })
		tail := readTail(f.path, 512<<10)
		eachLine(tail, func(l []byte) bool { parse(l, false); return true })
		s.Model = lastModel(tail)
		for _, cand := range []string{custom, ai, summary, firstPrompt} {
			if s.Title == "" {
				s.Title = cand
			}
		}
		if s.Title == "" {
			continue // empty or only command noise
		}
		if s.LastPrompt == "" {
			s.LastPrompt = firstPrompt
		}
		out = append(out, s)
	}
	return out
}

// ---------- Codex: <home>/sessions/YYYY/MM/DD/rollout-*.jsonl ----------

func scanCodex(t *Tool, a Account) []Session {
	h := accountHome(t, a)
	names := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(h, "session_index.jsonl")); err == nil {
		eachLine(b, func(l []byte) bool {
			var v struct {
				ID   string `json:"id"`
				Name string `json:"thread_name"`
			}
			if json.Unmarshal(l, &v) == nil && v.ID != "" && v.Name != "" {
				names[v.ID] = v.Name
			}
			return true
		})
	}
	var files []fileStat
	filepath.WalkDir(filepath.Join(h, "sessions"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasPrefix(d.Name(), "rollout-") {
			return nil
		}
		if info, err := d.Info(); err == nil {
			files = append(files, fileStat{p, info.ModTime()})
		}
		return nil
	})
	var out []Session
	for _, f := range newestFiles(files, perAccountLimit) {
		head, _ := readHead(f.path, 64<<10)
		s := Session{Tool: "codex", Account: a, Path: f.path, Updated: f.mod}
		eachLine(head, func(l []byte) bool {
			var v struct {
				Type    string `json:"type"`
				Payload struct {
					ID       string `json:"id"`
					Cwd      string `json:"cwd"`
					Provider string `json:"model_provider"`
					Source   any    `json:"source"`
				} `json:"payload"`
			}
			if json.Unmarshal(l, &v) == nil && v.Type == "session_meta" {
				s.ID, s.Cwd, s.Provider = v.Payload.ID, v.Payload.Cwd, v.Payload.Provider
				if src, ok := v.Payload.Source.(string); ok && src == "exec" {
					s.ID = "" // non-interactive runs are not resumable chats
				}
			}
			return false
		})
		if s.ID == "" {
			continue
		}
		s.Title = names[s.ID]
		tail := readTail(f.path, 256<<10)
		s.LastPrompt = codexLastPrompt(tail)
		if s.Model = lastModel(tail); s.Model == "" {
			s.Model = lastModel(head)
		}
		if s.Title == "" {
			s.Title = s.LastPrompt
		}
		if s.Title == "" {
			continue
		}
		out = append(out, s)
	}
	return out
}

func codexLastPrompt(b []byte) string {
	last := ""
	eachLine(b, func(l []byte) bool {
		if !bytes.Contains(l, []byte(`"user_message"`)) {
			return true
		}
		var v struct {
			Payload struct {
				Type    string `json:"type"`
				Message string `json:"message"`
			} `json:"payload"`
		}
		if json.Unmarshal(l, &v) == nil && v.Payload.Type == "user_message" {
			if p := cleanPrompt(v.Payload.Message); p != "" {
				last = p
			}
		}
		return true
	})
	return last
}

// ---------- Kimi Code: session_index.jsonl + state.json ----------

func scanKimi(t *Tool, a Account) []Session {
	h := accountHome(t, a)
	b, err := os.ReadFile(filepath.Join(h, "session_index.jsonl"))
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	var out []Session
	eachLine(b, func(l []byte) bool {
		var v struct {
			ID      string `json:"sessionId"`
			Dir     string `json:"sessionDir"`
			WorkDir string `json:"workDir"`
		}
		if json.Unmarshal(l, &v) != nil || v.ID == "" || seen[v.ID] {
			return true
		}
		seen[v.ID] = true
		var st struct {
			Title      string `json:"title"`
			Cwd        string `json:"cwd"`
			LastPrompt string `json:"lastPrompt"`
			Archived   bool   `json:"archived"`
			UpdatedAt  int64  `json:"updatedAt"`
		}
		if readJSONPrefix(filepath.Join(v.Dir, "state.json"), &st) != nil || st.Archived {
			return true
		}
		s := Session{Tool: "kimi", Account: a, ID: v.ID, Title: st.Title, Cwd: st.Cwd,
			LastPrompt: cleanPrompt(st.LastPrompt), Path: v.Dir, Updated: time.UnixMilli(st.UpdatedAt)}
		if s.Cwd == "" {
			s.Cwd = v.WorkDir
		}
		s.Model = lastModel(readTail(filepath.Join(v.Dir, "agents", "main", "wire.jsonl"), 128<<10))
		s.Cwd = filepath.FromSlash(s.Cwd)
		if s.Title == "" {
			s.Title = s.LastPrompt
		}
		if s.Title != "" {
			out = append(out, s)
		}
		return true
	})
	return out
}

// presetForSession picks the preset used to resume: the codex profile that
// matches the session's provider, otherwise the tool's first preset.
func presetForSession(c *Config, s Session) Preset {
	var first *Preset
	for i := range c.Presets {
		p := &c.Presets[i]
		if p.Tool != s.Tool {
			continue
		}
		if first == nil {
			first = p
		}
		if s.Provider != "" && p.Provider == s.Provider {
			return *p
		}
	}
	if first != nil {
		return *first
	}
	return Preset{ID: s.Tool, Name: toolByID(s.Tool).Name, Tool: s.Tool}
}
