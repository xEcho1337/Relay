package relay

import (
	"sync"
	"testing"
)

func testHandshakeEvent() HandshakeEvent {
	return HandshakeEvent{
		ConnectionID: 7,
		Protocol:     767,
		Host:         "lobby.testing.it",
		Port:         25565,
		NextState:    Login,
		ClientIP:     "192.0.2.10",
	}
}

func testLoginEvent() LoginEvent {
	return LoginEvent{
		ConnectionID: 7,
		Username:     "Steve",
		UUID:         "uuid-1",
		Backend:      NewBackendServer("lobby", "127.0.0.1", 25566, ForwardingNone),
	}
}

func allowHandshake(HandshakeEvent) (Decision, string) {
	return Allow, ""
}

func TestEmitWithoutSubscribers(t *testing.T) {
	b := NewBus()
	if d, p := b.Handshake.Emit(testHandshakeEvent()); d != Allow || p != "" {
		t.Fatalf("handshake = (%d, %q), want (allow, \"\")", d, p)
	}
	if d, p := b.Login.Emit(testLoginEvent()); d != Allow || p != "" {
		t.Fatalf("login = (%d, %q), want (allow, \"\")", d, p)
	}
	b.Disconnect.Emit(DisconnectEvent{})
}

func TestHandshakeAllowAndOverride(t *testing.T) {
	b := NewBus()
	b.Handshake.Subscribe(allowHandshake)
	b.Handshake.Subscribe(func(e HandshakeEvent) (Decision, string) {
		if e.ConnectionID != 7 || e.Host != "lobby.testing.it" {
			t.Errorf("event = %+v, fields not forwarded", e)
		}
		return OverrideBackend, "10.0.0.1:25566"
	})
	b.Handshake.Subscribe(func(HandshakeEvent) (Decision, string) {
		return OverrideBackend, "10.0.0.2:25566"
	})

	d, payload := b.Handshake.Emit(testHandshakeEvent())
	if d != OverrideBackend {
		t.Fatalf("decision = %d, want override", d)
	}
	if payload != "10.0.0.2:25566" {
		t.Fatalf("payload = %q, want last override", payload)
	}
}

func TestDenyShortCircuits(t *testing.T) {
	b := NewBus()
	calls := 0
	b.Login.Subscribe(func(LoginEvent) (Decision, string) {
		calls++
		return OverrideBackend, "10.0.0.1:25566"
	})
	b.Login.Subscribe(func(LoginEvent) (Decision, string) {
		calls++
		return Deny, "banned"
	})
	b.Login.Subscribe(func(LoginEvent) (Decision, string) {
		calls++
		return Allow, ""
	})

	d, reason := b.Login.Emit(testLoginEvent())
	if d != Deny || reason != "banned" {
		t.Fatalf("got (%d, %q), want (deny, banned)", d, reason)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2 (short-circuit)", calls)
	}
}

func TestSubscribeNilIgnored(t *testing.T) {
	b := NewBus()
	b.Handshake.Subscribe(nil)
	b.Login.Subscribe(nil)
	b.Disconnect.Subscribe(nil)
	if d, _ := b.Handshake.Emit(testHandshakeEvent()); d != Allow {
		t.Fatal("nil handler changed the decision")
	}
}

func TestDisconnectNotifiesAll(t *testing.T) {
	b := NewBus()
	var got []string
	var mu sync.Mutex
	for _, name := range []string{"a", "b", "c"} {
		name := name
		b.Disconnect.Subscribe(func(e DisconnectEvent) {
			if e.Username != "Steve" || e.Reason != "quit" {
				t.Errorf("event = %+v, fields not forwarded", e)
			}
			mu.Lock()
			got = append(got, name)
			mu.Unlock()
		})
	}
	b.Disconnect.Emit(DisconnectEvent{ConnectionID: 7, Username: "Steve", Reason: "quit"})
	if len(got) != 3 {
		t.Fatalf("notified = %d, want 3", len(got))
	}
}

func TestBusConcurrent(t *testing.T) {
	b := NewBus()
	var wg sync.WaitGroup
	for range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			b.Handshake.Subscribe(allowHandshake)
			_, _ = b.Handshake.Emit(testHandshakeEvent())
			b.Disconnect.Subscribe(func(DisconnectEvent) {})
			b.Disconnect.Emit(DisconnectEvent{})
		}()
	}
	wg.Wait()
}

func TestUnsubscribeConcurrent(t *testing.T) {
	b := NewBus()
	handler := b.Login.Subscribe(func(LoginEvent) {})

	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			handler.Unsubscribe()
		}()
	}
	wg.Wait()

	if d, _ := b.Login.Emit(testLoginEvent()); d != Allow {
		t.Fatal("unsubscribed handler still ran")
	}
}
