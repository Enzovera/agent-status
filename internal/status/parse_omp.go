package status

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ompPayload is what the oh-my-pi extension (clients/omp/agent-status.ts) sends:
// one flat object per event, already reduced to what the page shows.
type ompPayload struct {
	Host    string `json:"host"`
	Type    string `json:"type"`
	Session string `json:"session"`
	Cwd     string `json:"cwd"`
	Title   string `json:"title"`
	Model   string `json:"model"`
	PID     int    `json:"pid"`
	Agent   *struct {
		Kind     string `json:"kind"` // "main" | "sub"
		ID       string `json:"id"`   // registry id: "Main", "0-Explore"
		Name     string `json:"name"` // agent definition: "task", "explore"
		ParentID string `json:"parentId"`
	} `json:"agent"`

	Prompt            string          `json:"prompt"`
	Text              string          `json:"text"`
	StopReason        string          `json:"stopReason"`
	Error             string          `json:"error"`
	WillContinue      bool            `json:"willContinue"`
	AwaitingAsyncWork bool            `json:"awaitingAsyncWork"`
	Tool              string          `json:"tool"`
	Intent            string          `json:"intent"`
	Args              json.RawMessage `json:"args"`
	IsError           bool            `json:"isError"`
	Approved          bool            `json:"approved"`
	Reason            string          `json:"reason"`
	Aborted           bool            `json:"aborted"`
	Skipped           bool            `json:"skipped"`
	Attempt           int             `json:"attempt"`
	MaxAttempts       int             `json:"maxAttempts"`
}

// ompAgentRef names an omp agent within one process on one machine.
func ompAgentRef(host string, pid int, id string) string {
	if id == "" {
		return ""
	}
	return "omp/" + host + "/" + strconv.Itoa(pid) + "/" + id
}

// ParseOMP maps an event forwarded by the oh-my-pi extension to an Event.
// fallbackHost is used when the extension did not report its host name.
func ParseOMP(fallbackHost string, body []byte, at time.Time) (Event, error) {
	var p ompPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return Event{}, fmt.Errorf("omp payload: %w", err)
	}
	host := firstNonEmpty(p.Host, fallbackHost)
	ev := Event{
		Agent:     "omp",
		Host:      host,
		SessionID: p.Session,
		Cwd:       p.Cwd,
		Kind:      p.Type,
		At:        at,
		Model:     clip(p.Model),
		Task:      clip(p.Title),
	}
	if a := p.Agent; a != nil {
		ev.AgentRef = ompAgentRef(host, p.PID, a.ID)
		if a.Kind == "sub" {
			// A subagent runs as a session of its own; the server finds its
			// parent's session from the parent's registry id.
			ev.ParentRef = ompAgentRef(host, p.PID, a.ParentID)
			ev.Subagent = clip(a.Name)
		}
	}
	switch p.Type {
	case "session_start":
		ev.State = StateIdle
	case "session_shutdown":
		ev.State = StateEnded
	case "prompt":
		ev.State = StateWorking
		ev.Prompt = clipLong(p.Prompt)
		if ev.Task == "" {
			ev.Task = clip(firstLine(p.Prompt))
		}
	case "agent_start":
		ev.State = StateWorking
	case "agent_end":
		ev.Message = clipLong(p.Text)
		switch {
		case p.WillContinue && !p.AwaitingAsyncWork:
			// An automatic continuation follows at once: still working.
		case p.StopReason == "error":
			ev.State = StateError
			ev.Detail = clip("błąd: " + firstNonEmpty(p.Error, "API"))
			ev.Message = clipLong(firstNonEmpty(p.Error, p.Text))
		case p.StopReason == "aborted":
			ev.State = StateIdle
			ev.Detail = "przerwane przez Ciebie"
		default:
			// Also when background subagents may wake the session later: until
			// then nobody works in it.
			ev.State = StateIdle
			ev.Detail = clip(p.Text)
			ev.EndsTurn = true
		}
	case "tool_start":
		ev.State = StateWorking
		ev.Tool = clip(p.Tool)
		ev.Detail = toolDetail(firstNonEmpty(p.Tool, "narzędzie"), p.Args)
		if p.Intent != "" && ev.Detail == p.Tool {
			ev.Detail = clip(p.Tool + ": " + p.Intent)
		}
		if p.Tool == "ask" {
			// The ask tool shows a form and waits for the answer.
			ev.State = StateWaiting
			ev.Detail = "pytanie"
			ev.WaitFor = waitKey("", p.Tool)
		}
	case "tool_end":
		// The tool name goes to Reason: Tool counts a call, and tool_start did.
		ev.Reason = clip(p.Tool)
		ev.Resolves = waitKey("", p.Tool)
		if p.IsError {
			ev.Failed = true
			ev.Detail = clip("błąd narzędzia: " + p.Tool)
		}
	case "approval_requested":
		ev.State = StateWaiting
		ev.Permission = true
		ev.Detail = clip("zgoda: " + firstNonEmpty(p.Prompt, p.Tool))
		ev.WaitFor = waitKey("", "approval|"+p.Tool)
	case "approval_resolved":
		ev.Resolves = waitKey("", "approval|"+p.Tool)
		if !p.Approved {
			ev.Detail = clip("odmowa: " + p.Tool)
		}
	case "compaction_start":
		ev.Reason = p.Reason
		ev.Detail = "kompaktuje kontekst"
		if p.Reason == "threshold" || p.Reason == "overflow" {
			ev.Detail += " (auto)"
		}
	case "compaction_end":
		if !p.Aborted && !p.Skipped && p.Error == "" {
			ev.Detail = "kontekst skompaktowany"
			ev.Compacted = true
		}
	case "retry_start":
		ev.Detail = clip(fmt.Sprintf("ponawia %d/%d: %s", p.Attempt, p.MaxAttempts, p.Error))
	}
	return ev, nil
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}
