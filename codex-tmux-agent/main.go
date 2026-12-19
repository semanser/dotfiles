package main

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"
	"unicode"
)

const (
	stateRunning  = "running"
	stateWaiting  = "waiting"
	stateComplete = "complete"
)

type stateFile struct {
	Sessions map[string]agentSession `json:"sessions"`
}

type agentSession struct {
	TmuxSession string `json:"tmux_session"`
	Pane        string `json:"pane,omitempty"`
	CWD         string `json:"cwd,omitempty"`
	Title       string `json:"title,omitempty"`
	Status      string `json:"status"`
	Managed     bool   `json:"managed,omitempty"`
	UpdatedAt   int64  `json:"updated_at"`
	StartedAt   int64  `json:"started_at"`
	LastEvent   string `json:"last_event,omitempty"`
}

type hookPayload map[string]any

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "hook":
		return hook(args[1:])
	case "status":
		return status(args[1:])
	default:
		return usage()
	}
}

func usage() error {
	return errors.New("usage: codex-tmux-agent {hook|status}")
}

func hook(args []string) error {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	event := fs.String("event", "", "Codex hook event")
	statusFlag := fs.String("status", "", "explicit status")
	sessionFlag := fs.String("session", "", "tmux session")
	if err := fs.Parse(args); err != nil {
		return err
	}
	payload, _ := readHookPayload(os.Stdin)
	if os.Getenv("CODEX_TMUX_AGENT_MANAGED") != "1" {
		return nil
	}
	session := firstNonEmpty(envTmuxSession(), os.Getenv("CODEX_TMUX_AGENT_SESSION"), *sessionFlag, payloadString(payload, "tmux_session"), payloadString(payload, "session_name"))
	if session == "" {
		return nil
	}
	pane := os.Getenv("TMUX_PANE")
	key := firstNonEmpty(pane, session)
	cwd := firstNonEmpty(payloadString(payload, "cwd"), os.Getenv("PWD"))
	title := firstNonEmpty(titleFromPayload(payload), os.Getenv("CODEX_TMUX_AGENT_TITLE"))
	st := firstNonEmpty(*statusFlag, statusForEvent(*event))
	if st == "" {
		st = stateRunning
	}

	err := upsert(key, func(s *agentSession) {
		s.TmuxSession = session
		s.Pane = firstNonEmpty(pane, s.Pane)
		s.CWD = firstNonEmpty(cwd, s.CWD)
		s.Title = firstNonEmpty(title, s.Title, initialTitle(cwd, ""))
		s.Status = st
		s.Managed = true
		s.LastEvent = firstNonEmpty(*event, "hook")
	})
	if err != nil {
		return err
	}
	return nil
}

func status(args []string) error {
	fs := flag.NewFlagSet("status", flag.ContinueOnError)
	tmuxStyle := fs.Bool("tmux", false, "print tmux status format")
	all := fs.Bool("all", false, "include stale sessions")
	if err := fs.Parse(args); err != nil {
		return err
	}
	st, err := readState()
	if err != nil {
		return err
	}
	if *tmuxStyle {
		syncTmuxNames(st)
		st, _ = readState()
	}
	now := time.Now()
	var sessions []agentSession
	for _, s := range st.Sessions {
		if !*all && now.Sub(time.Unix(s.UpdatedAt, 0)) > 24*time.Hour {
			continue
		}
		if !*all && !tmuxSessionExists(s.TmuxSession) {
			continue
		}
		sessions = append(sessions, s)
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].StartedAt < sessions[j].StartedAt
	})
	if *tmuxStyle {
		fmt.Print(tmuxDots(sessions))
		return nil
	}
	for _, s := range sessions {
		fmt.Printf("%s\t%s\t%s\n", s.Status, s.TmuxSession, s.Title)
	}
	return nil
}

func syncTmuxNames(st stateFile) {
	changed := false
	for key, s := range st.Sessions {
		if !s.Managed {
			continue
		}
		session := s.TmuxSession
		if s.Pane != "" {
			session = firstNonEmpty(tmuxSessionForPane(s.Pane), session)
		}
		if session == "" || !tmuxSessionExists(session) {
			continue
		}
		newName, err := applyTmuxName(session, s.Title, s.Status)
		if err != nil {
			continue
		}
		if newName != s.TmuxSession {
			s.TmuxSession = newName
			st.Sessions[key] = s
			changed = true
		}
	}
	if changed {
		_ = writeState(st)
	}
}

func statusForEvent(event string) string {
	switch event {
	case "PermissionRequest", "Stop":
		return stateWaiting
	case "CodexExit":
		return stateComplete
	case "SessionStart", "UserPromptSubmit", "PreToolUse", "PostToolUse", "SubagentStart", "SubagentStop", "PreCompact", "PostCompact":
		return stateRunning
	default:
		return ""
	}
}

func readHookPayload(r io.Reader) (hookPayload, error) {
	data, err := io.ReadAll(io.LimitReader(r, 1<<20))
	if err != nil || len(strings.TrimSpace(string(data))) == 0 {
		return nil, err
	}
	var payload hookPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, err
	}
	return payload, nil
}

func titleFromPayload(payload hookPayload) string {
	for _, key := range []string{"title", "session_title", "conversation_title", "prompt", "user_prompt"} {
		if v := payloadString(payload, key); v != "" {
			return summarize(v)
		}
	}
	if msg := nestedString(payload, "message", "content"); msg != "" {
		return summarize(msg)
	}
	return ""
}

func payloadString(payload hookPayload, key string) string {
	if payload == nil {
		return ""
	}
	v, ok := payload[key]
	if !ok {
		return ""
	}
	switch x := v.(type) {
	case string:
		return strings.TrimSpace(x)
	case fmt.Stringer:
		return strings.TrimSpace(x.String())
	default:
		return ""
	}
}

func nestedString(payload hookPayload, keys ...string) string {
	var v any = payload
	for _, key := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			return ""
		}
		v = m[key]
	}
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func upsert(session string, update func(*agentSession)) error {
	path, err := statePath()
	if err != nil {
		return err
	}
	lock, unlock, err := lockState(path)
	if err != nil {
		return err
	}
	defer unlock()
	_ = lock

	st, _ := readState()
	if st.Sessions == nil {
		st.Sessions = map[string]agentSession{}
	}
	now := time.Now().Unix()
	s := st.Sessions[session]
	if s.StartedAt == 0 {
		s.StartedAt = now
	}
	s.UpdatedAt = now
	update(&s)
	st.Sessions[session] = s
	return writeState(st)
}

func readState() (stateFile, error) {
	path, err := statePath()
	if err != nil {
		return stateFile{Sessions: map[string]agentSession{}}, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return stateFile{Sessions: map[string]agentSession{}}, nil
	}
	if err != nil {
		return stateFile{Sessions: map[string]agentSession{}}, err
	}
	var st stateFile
	if err := json.Unmarshal(data, &st); err != nil {
		return stateFile{Sessions: map[string]agentSession{}}, err
	}
	if st.Sessions == nil {
		st.Sessions = map[string]agentSession{}
	}
	return st, nil
}

func writeState(st stateFile) error {
	path, err := statePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func lockState(path string) (*os.File, func(), error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, func() {}, err
	}
	lockPath := path + ".lock"
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, func() {}, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, func() {}, err
	}
	return f, func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

func statePath() (string, error) {
	if v := os.Getenv("CODEX_TMUX_AGENT_STATE"); v != "" {
		return v, nil
	}
	return filepath.Join("/tmp", "codex-tmux-agent-"+fmt.Sprint(os.Getuid()), "state.json"), nil
}

func initialTitle(cwd, prompt string) string {
	if strings.TrimSpace(prompt) != "" {
		return summarize(prompt)
	}
	if cwd != "" {
		return filepath.Base(cwd)
	}
	return "codex"
}

func summarize(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len([]rune(s)) <= 32 {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:32]))
}

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	lastDash := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash {
			b.WriteByte('-')
			lastDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		sum := sha1.Sum([]byte(time.Now().String()))
		out = "codex-" + hex.EncodeToString(sum[:])[:8]
	}
	if len(out) > 24 {
		out = out[:24]
	}
	return strings.Trim(out, "-")
}

func envTmuxSession() string {
	pane := os.Getenv("TMUX_PANE")
	if pane == "" {
		return ""
	}
	return tmuxSessionForPane(pane)
}

func tmuxSessionForPane(pane string) string {
	if pane == "" {
		return ""
	}
	out, err := tmuxOutput("display-message", "-p", "-t", pane, "#{session_name}")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func tmuxSessionExists(name string) bool {
	return runTmux("has-session", "-t", name) == nil
}

func applyTmuxName(session, title, status string) (string, error) {
	if title == "" {
		title = session
	}
	prefix := map[string]string{
		stateRunning:  "[RUNNING]",
		stateWaiting:  "[INPUT]",
		stateComplete: "[DONE]",
	}[status]
	if prefix == "" {
		prefix = "[CODEX]"
	}
	newName := prefix + " " + slug(title)
	if newName == session || tmuxSessionExists(newName) {
		_ = runTmux("set-option", "-t", session, "@codex_agent_status", status)
		return session, nil
	}
	if err := runTmux("rename-session", "-t", session, newName); err != nil {
		return session, err
	}
	_ = runTmux("set-option", "-t", newName, "@codex_agent_managed", "1")
	_ = runTmux("set-option", "-t", newName, "@codex_agent_status", status)
	return newName, nil
}

func tmuxDots(sessions []agentSession) string {
	counts := map[string]int{}
	for _, s := range sessions {
		counts[s.Status]++
	}
	statuses := []string{stateWaiting, stateRunning, stateComplete}
	var parts []string
	for _, status := range statuses {
		count := counts[status]
		if count == 0 {
			continue
		}
		part := "#[fg=" + statusColor(status) + "]●"
		if count > 1 {
			part += "#[fg=default] " + fmt.Sprint(count)
		}
		parts = append(parts, part)
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, "#[fg=default] ")
}

func statusColor(status string) string {
	switch status {
	case stateRunning:
		return "blue"
	case stateWaiting:
		return "yellow"
	case stateComplete:
		return "green"
	default:
		return "default"
	}
}

func runTmux(args ...string) error {
	cmd := exec.Command("tmux", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return fmt.Errorf("tmux %s: %s", strings.Join(args, " "), msg)
	}
	return nil
}

func tmuxOutput(args ...string) (string, error) {
	cmd := exec.Command("tmux", args...)
	out, err := cmd.Output()
	return string(out), err
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
