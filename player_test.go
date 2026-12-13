package relay

import (
	"strings"
	"testing"
)

func TestPlayerValidate(t *testing.T) {
	if err := testPlayer("uuid-1", "Steve").Validate(); err != nil {
		t.Fatalf("valid player rejected: %v", err)
	}

	cases := map[string]Player{
		"empty username":    testPlayer("uuid-1", ""),
		"username too long": testPlayer("uuid-1", strings.Repeat("a", MaxUsernameLen+1)),
		"empty uuid":        testPlayer("", "Steve"),
	}
	for name, p := range cases {
		t.Run(name, func(t *testing.T) {
			if err := p.Validate(); err == nil {
				t.Fatal("Validate: expected error, got nil")
			}
		})
	}
}

func TestPlayerKickBinding(t *testing.T) {
	var got string
	bound := testPlayer("uuid-1", "Steve").withKick(func(reason string) bool {
		got = reason
		return true
	})

	if !bound.Kick("bye") {
		t.Fatal("Kick = false, want true")
	}
	if got != "bye" {
		t.Fatalf("reason = %q, want bye", got)
	}

	unbound := testPlayer("uuid-1", "Steve")
	if unbound.Kick("bye") {
		t.Fatal("unbound Kick = true, want false")
	}
}

func TestManagerSetPlayerReplaces(t *testing.T) {
	m := newConnectionManager()
	c := m.Add("192.0.2.1:1")

	if !m.SetPlayer(c.ID, testPlayer("uuid-1", "Steve")) {
		t.Fatal("SetPlayer failed")
	}

	moved := testPlayer("uuid-1", "Steve")
	moved.Backend = "127.0.0.1:25567"
	if !m.SetPlayer(c.ID, moved) {
		t.Fatal("SetPlayer (replace) failed")
	}

	got, _ := m.Get(c.ID)
	if got.Player.Backend != "127.0.0.1:25567" {
		t.Fatalf("Backend = %q after replace", got.Player.Backend)
	}
	if m.Count() != 1 {
		t.Fatalf("Count = %d, want 1", m.Count())
	}
}
