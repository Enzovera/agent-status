package web

import (
	"testing"
	"time"
)

func TestDedupe(t *testing.T) {
	var d dedupe
	t0 := time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	body := []byte(`{"type":"session.tool.called"}`)
	if !d.fresh("/hook/opencode", "mac", body, t0) {
		t.Fatal("first delivery must pass")
	}
	for i := 0; i < 3; i++ {
		if d.fresh("/hook/opencode", "mac", body, t0.Add(time.Millisecond)) {
			t.Fatal("copy within the window must be dropped")
		}
	}
	if !d.fresh("/hook/opencode", "other", body, t0) {
		t.Error("same body from another machine is another event")
	}
	if !d.fresh("/hook/opencode", "mac", body, t0.Add(3*time.Second)) {
		t.Error("the same body later is a new event")
	}
}

func TestDedupeOpenCodeCopies(t *testing.T) {
	var d dedupe
	t0 := time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC)
	a := []byte(`{"host":"mac","directory":"/a","type":"session.tool.called","data":{"sessionID":"c","parentID":"p","id":"1"}}`)
	b := []byte(`{"host":"mac","directory":"/b","type":"session.tool.called","data":{"id":"1","sessionID":"c"}}`)
	if !d.fresh("/hook/opencode", "mac", a, t0) {
		t.Fatal("first delivery must pass")
	}
	if d.fresh("/hook/opencode", "mac", b, t0.Add(time.Millisecond)) {
		t.Error("another plugin copy's delivery (other directory, no parentID) must be dropped")
	}
	c := []byte(`{"host":"mac","directory":"/a","type":"session.tool.called","data":{"sessionID":"c","id":"2"}}`)
	if !d.fresh("/hook/opencode", "mac", c, t0.Add(time.Millisecond)) {
		t.Error("another tool call is another event")
	}
}
