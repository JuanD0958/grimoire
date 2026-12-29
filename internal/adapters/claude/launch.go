package claude

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"github.com/JuanD0958/grimoire/internal/adapters/fsstore"
	"github.com/JuanD0958/grimoire/internal/domain/session"
	"github.com/JuanD0958/grimoire/internal/ports"
)

var _ ports.SessionRuntime = (*Runtime)(nil)

// hookEvents maps Claude Code hook names to the event names Grimoire's hook
// bridge records (`grimoire hook <name>`).
var hookEvents = []struct{ claude, grimoire string }{
	{"SessionStart", "session-start"},
	{"UserPromptSubmit", "prompt"},
	{"PreToolUse", "pre-tool"},
	{"PostToolUse", "post-tool"},
	{"Stop", "stop"},
	{"Notification", "notification"},
	{"SessionEnd", "session-end"},
}

// envDrop lists inherited variables that describe the *parent* Claude Code
// session when Grimoire itself was started from one. Passing them on makes the
// child think it's nested (e.g. transcript saving off, which breaks --resume)
// and would leak the parent's messaging token (security S13). User
// configuration such as CLAUDE_CONFIG_DIR is kept.
var envDrop = []string{
	"CLAUDECODE=", "CLAUDE_PID=",
	"CLAUDE_CODE_CHILD_SESSION=", "CLAUDE_CODE_ENTRYPOINT=", "CLAUDE_CODE_EXECPATH=",
	"CLAUDE_CODE_MESSAGING_SOCKET=", "CLAUDE_CODE_MESSAGING_TOKEN=",
	"CLAUDE_CODE_SESSION_ATTENDED=", "CLAUDE_CODE_SESSION_ID=", "CLAUDE_CODE_SSE_PORT=",
}

// Launch implements ports.SessionRuntime. It writes settings.json (hooks +
// deny rules only) and system-prompt.md into req.RuntimeDir and returns:
//
//	claude (--session-id|--resume) <id> --settings … --add-dir <task> [--add-dir <specs>] --append-system-prompt-file … [extra]
func (r *Runtime) Launch(ctx context.Context, req ports.LaunchRequest) (ports.LaunchSpec, error) {
	if !session.ValidID(req.SessionID) {
		return ports.LaunchSpec{}, fmt.Errorf("invalid session id %q", req.SessionID)
	}
	bin, err := exec.LookPath(r.Binary)
	if err != nil {
		return ports.LaunchSpec{}, fmt.Errorf("%s not found: %w", r.Binary, err)
	}
	settingsPath := filepath.Join(req.RuntimeDir, "settings.json")
	settings, err := SettingsJSON(req.HookCommand, req.ProtectedPaths)
	if err != nil {
		return ports.LaunchSpec{}, err
	}
	if err := fsstore.WriteFileAtomic(settingsPath, settings, 0o600); err != nil {
		return ports.LaunchSpec{}, err
	}
	promptPath := filepath.Join(req.RuntimeDir, "system-prompt.md")
	if err := fsstore.WriteFileAtomic(promptPath, []byte(SystemPrompt(req)), 0o600); err != nil {
		return ports.LaunchSpec{}, err
	}

	argv := []string{bin}
	if req.Resume {
		argv = append(argv, "--resume", req.SessionID)
	} else {
		argv = append(argv, "--session-id", req.SessionID)
	}
	if req.Workflow != nil && r.PluginRoot != "" {
		dir := PluginDir(r.PluginRoot, req.EnvID, req.Workflow.ID)
		if err := GeneratePlugin(dir, *req.Workflow, r.GrimoireVersion); err != nil {
			return ports.LaunchSpec{}, fmt.Errorf("generate skills plugin: %w", err)
		}
		argv = append(argv, "--plugin-dir", dir)
	}
	argv = append(argv, "--settings", settingsPath)
	if req.TaskDir != "" {
		argv = append(argv, "--add-dir", req.TaskDir)
	}
	if req.Specs.Dir != "" {
		argv = append(argv, "--add-dir", req.Specs.Dir)
	}
	argv = append(argv, "--append-system-prompt-file", promptPath)
	argv = append(argv, req.ExtraArgs...)

	env := make([]string, 0, len(os.Environ())+len(req.Env)+2)
	for _, kv := range os.Environ() {
		if !dropped(kv) {
			env = append(env, kv)
		}
	}
	env = append(env, "TERM=xterm-256color", "COLORTERM=truecolor")
	env = append(env, req.Env...)
	return ports.LaunchSpec{Argv: argv, Env: env, Dir: req.Worktree}, nil
}

func dropped(kv string) bool {
	for _, p := range envDrop {
		if strings.HasPrefix(kv, p) {
			return true
		}
	}
	return strings.HasPrefix(kv, "TERM=") || strings.HasPrefix(kv, "COLORTERM=")
}

// SettingsJSON builds the per-session --settings file: hooks that call the
// hook bridge, plus deny rules for protected files. Absolute paths in
// permission rules need the "//" prefix (verified in M0, B4).
func SettingsJSON(hookCommand []string, protected []string) ([]byte, error) {
	type hook struct {
		Type    string `json:"type"`
		Command string `json:"command"`
	}
	type matcher struct {
		Matcher string `json:"matcher,omitempty"`
		Hooks   []hook `json:"hooks"`
	}
	hooks := map[string][]matcher{}
	prefix := shellJoin(hookCommand)
	for _, h := range hookEvents {
		m := matcher{Hooks: []hook{{Type: "command", Command: prefix + " " + h.grimoire}}}
		if h.claude == "PreToolUse" || h.claude == "PostToolUse" {
			m.Matcher = "*"
		}
		hooks[h.claude] = []matcher{m}
	}
	deny := []string{}
	for _, p := range protected {
		abs := "//" + strings.TrimPrefix(filepath.Clean(p), "/")
		deny = append(deny, "Read("+abs+")", "Edit("+abs+")")
	}
	return json.MarshalIndent(map[string]any{
		"permissions": map[string]any{"deny": deny},
		"hooks":       hooks,
	}, "", "  ")
}

// shellJoin quotes argv for the shell that runs hook commands.
func shellJoin(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && strings.IndexFunc(a, unsafeShellRune) < 0 {
			out[i] = a
			continue
		}
		out[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
	}
	return strings.Join(out, " ")
}

func unsafeShellRune(r rune) bool {
	safe := strings.ContainsRune("/-_.:+", r) ||
		r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
	return !safe
}

// SystemPrompt is the short task context appended to Claude's system prompt.
// It points to files instead of inlining them.
func SystemPrompt(req ports.LaunchRequest) string {
	var b strings.Builder
	b.WriteString("# Grimoire task context\n")
	fmt.Fprintf(&b, "You are working on ticket %s %q in environment %s.\n", req.TaskKey, req.TaskTitle, req.EnvID)
	fmt.Fprintf(&b, "- Worktree (your cwd): %s (branch %s)\n", req.Worktree, req.Branch)
	if req.TaskDir != "" {
		fmt.Fprintf(&b, "- Task folder: %s/ — read ticket.md there first if it exists.\n", req.TaskDir)
		b.WriteString("- task.yaml in the task folder is managed by Grimoire; don't edit it.\n")
	}
	if w := req.Workflow; w != nil {
		fmt.Fprintf(&b, "- Workflow: %s. Run stages with the Grimoire skills (%s). Stage outputs go in the task folder.\n", w.ID, skillList(*w))
	}
	if req.Specs.Dir != "" {
		fmt.Fprintf(&b, "- Living specs (private, read only the capabilities context.md lists): %s/ — index: %s/index.md\n", req.Specs.Dir, req.Specs.Dir)
		switch {
		case req.Specs.ExternalDir != "":
			fmt.Fprintf(&b, "- External spec folder (committed with the branch; write there only if the developer chooses it at the archive checkpoint): %s/\n", req.Specs.ExternalDir)
		case req.Specs.Notice != "":
			fmt.Fprintf(&b, "- External spec folder: not available (%s)\n", req.Specs.Notice)
		}
	}
	if len(req.MemoryFiles) > 0 {
		fmt.Fprintf(&b, "- Repo memory (read when relevant): %s\n", strings.Join(req.MemoryFiles, ", "))
	}
	return b.String()
}

// FileReference implements ports.SessionRuntime: @path, @path#L<from> or
// @path#L<from>-<to>. A path with whitespace is quoted with the range inside
// the quotes: outside them the CLI drops the range (docs/open-questions.md Q-22).
// A path with `"` or `#` is refused (the CLI has no escape for them), and so
// is one with control characters: pasted, an ESC could end the paste and a
// CR or LF submit the prompt.
func (r *Runtime) FileReference(path string, from, to int) (string, bool) {
	if path == "" || strings.ContainsAny(path, `"#`) || strings.ContainsFunc(path, unicode.IsControl) {
		return "", false
	}
	ref := path
	if from > 0 {
		ref += fmt.Sprintf("#L%d", from)
		if to > from {
			ref += fmt.Sprintf("-%d", to)
		}
	}
	if strings.ContainsFunc(path, unicode.IsSpace) {
		ref = `"` + ref + `"`
	}
	return "@" + ref, true
}

// ParseHookEvent implements ports.SessionRuntime.
func (r *Runtime) ParseHookEvent(hook string, payload []byte) (session.Event, bool) {
	var p struct {
		SessionID string `json:"session_id"`
		Prompt    string `json:"prompt"`
		ToolName  string `json:"tool_name"`
		Message   string `json:"message"`
	}
	_ = json.Unmarshal(payload, &p)
	ev := session.Event{SessionID: p.SessionID, At: time.Now()}
	switch hook {
	case "session-start":
		ev.Kind = session.EventSessionStart
	case "prompt":
		ev.Kind, ev.Detail = session.EventPrompt, p.Prompt
	case "pre-tool":
		ev.Kind, ev.Detail = session.EventToolUse, p.ToolName
	case "post-tool":
		ev.Kind, ev.Detail = session.EventToolDone, p.ToolName
	case "stop":
		ev.Kind = session.EventStop
	case "notification":
		ev.Kind, ev.Detail = session.EventNotification, p.Message
	case "session-end":
		ev.Kind = session.EventSessionEnd
	default:
		return ev, false
	}
	return ev, true
}
