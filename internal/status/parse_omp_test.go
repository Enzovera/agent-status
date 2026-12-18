package status

import (
	"testing"
	"time"
)

func TestParseOMP(t *testing.T) {
	at := time.Now()
	parse := func(body string) Event {
		t.Helper()
		ev, err := ParseOMP("10.0.0.9", []byte(body), at)
		if err != nil {
			t.Fatal(err)
		}
		return ev
	}
	main := `"host":"mac","session":"s1","cwd":"/src/app","pid":42,"agent":{"kind":"main","id":"Main","name":"main"}`
	ev := parse(`{` + main + `,"type":"prompt","prompt":"Fix the login bug\nmore","model":"anthropic/claude-opus-5-5"}`)
	if ev.Agent != "omp" || ev.SessionID != "s1" || ev.State != StateWorking || ev.Task != "Fix the login bug" ||
		ev.Prompt != "Fix the login bug\nmore" || ev.Model != "anthropic/claude-opus-5-5" || ev.Cwd != "/src/app" {
		t.Errorf("prompt = %+v", ev)
	}
	if ev.AgentRef != "omp/mac/42/Main" || ev.ParentRef != "" || ev.Subagent != "" {
		t.Errorf("main refs = %q %q %q", ev.AgentRef, ev.ParentRef, ev.Subagent)
	}
	ev = parse(`{` + main + `,"type":"tool_start","tool":"bash","args":{"command":"go test ./..."}}`)
	if ev.State != StateWorking || ev.Tool != "bash" || ev.Detail != "bash: go test ./..." {
		t.Errorf("tool = %+v", ev)
	}
	ev = parse(`{` + main + `,"type":"tool_start","tool":"ask"}`)
	if ev.State != StateWaiting || ev.WaitFor != "|ask" {
		t.Errorf("ask = %+v", ev)
	}
	ev = parse(`{` + main + `,"type":"approval_requested","tool":"bash","prompt":"rm -rf build"}`)
	if ev.State != StateWaiting || !ev.Permission || ev.Detail != "zgoda: rm -rf build" {
		t.Errorf("approval = %+v", ev)
	}
	ev = parse(`{` + main + `,"type":"agent_end","text":"Done.","stopReason":"stop"}`)
	if ev.State != StateIdle || ev.Message != "Done." || !ev.EndsTurn {
		t.Errorf("end = %+v", ev)
	}
	ev = parse(`{` + main + `,"type":"agent_end","willContinue":true}`)
	if ev.State != "" {
		t.Errorf("continuing end changed state to %s", ev.State)
	}
	ev = parse(`{` + main + `,"type":"agent_end","stopReason":"error","error":"overloaded"}`)
	if ev.State != StateError || ev.Detail != "błąd: overloaded" {
		t.Errorf("error end = %+v", ev)
	}
	ev = parse(`{"session":"c1","type":"agent_start","pid":42,"agent":{"kind":"sub","id":"0-Explore","name":"explore","parentId":"Main"}}`)
	if ev.Host != "10.0.0.9" || ev.ParentRef != "omp/10.0.0.9/42/Main" || ev.Subagent != "explore" {
		t.Errorf("sub = %+v", ev)
	}
}

func TestOMPSubagentLinksToParent(t *testing.T) {
	st, _ := NewStore("")
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	apply := func(body string, at time.Time) {
		t.Helper()
		ev, err := ParseOMP("h", []byte(body), at)
		if err != nil {
			t.Fatal(err)
		}
		st.Apply(ev)
	}
	apply(`{"host":"mac","session":"p","type":"prompt","prompt":"Review","pid":7,"agent":{"kind":"main","id":"Main","name":"main"}}`, t0)
	apply(`{"host":"mac","session":"c","type":"prompt","prompt":"Find callers of Login","pid":7,"agent":{"kind":"sub","id":"0-Explore","name":"explore","parentId":"Main"}}`, t0.Add(time.Second))
	// Another omp process on the same machine has its own "Main".
	apply(`{"host":"mac","session":"q","type":"agent_start","pid":8,"agent":{"kind":"main","id":"Main","name":"main"}}`, t0.Add(2*time.Second))
	// An advisor reports from its parent's own session: not a subagent session.
	apply(`{"host":"mac","session":"p","type":"tool_start","tool":"read","pid":7,"agent":{"kind":"sub","id":"advisor","name":"advisor","parentId":"Main"}}`, t0.Add(3*time.Second))

	byID := map[string]Session{}
	for _, s := range st.List(t0.Add(4 * time.Second)) {
		byID[s.SessionID] = s
	}
	c := byID["c"]
	if c.ParentKey != "omp/mac/p" || c.SubagentType != "explore" || c.Task != "Find callers of Login" {
		t.Errorf("child = parent %q type %q task %q", c.ParentKey, c.SubagentType, c.Task)
	}
	if p := byID["p"]; p.ParentKey != "" || len(p.Subagents) != 1 || p.Subagents[0].ID != "c" {
		t.Errorf("parent = parent %q subagents %+v", p.ParentKey, p.Subagents)
	}
	if q := byID["q"]; q.ParentKey != "" {
		t.Errorf("other process's main got parent %q", q.ParentKey)
	}
}
