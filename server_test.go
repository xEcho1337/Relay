package relay

import "testing"

func TestManagerRegisterSearchUnregister(t *testing.T) {
	manager := newServerManager()
	lobby := NewBackendServer("Lobby", "127.0.0.1", 25566, ForwardingNone)

	manager.Register(lobby)
	if got := manager.Search("lobby"); got != lobby {
		t.Fatalf("Search() = %v, want lobby", got)
	}
	if got := manager.Count(); got != 1 {
		t.Fatalf("Count() = %d, want 1", got)
	}

	manager.Unregister(lobby)
	if got := manager.Search("lobby"); got != nil {
		t.Fatalf("Search() after Unregister() = %v, want nil", got)
	}
}

func TestManagerRegisterReplacesAndKeepsOrder(t *testing.T) {
	manager := newServerManager()
	lobby := NewBackendServer("lobby", "127.0.0.1", 25566, ForwardingNone)
	bedwars := NewBackendServer("bedwars", "127.0.0.1", 25567, ForwardingNone)
	manager.Register(lobby)
	manager.Register(bedwars)

	replacement := NewBackendServer("lobby", "10.0.0.1", 25566, ForwardingNone)
	manager.Register(replacement)

	list := manager.List()
	if len(list) != 2 || list[0] != replacement || list[1] != bedwars {
		t.Fatalf("List() = %v, want replacement first and bedwars second", list)
	}
	if got := manager.Search("lobby"); got != replacement {
		t.Fatalf("Search() = %v, want replacement", got)
	}
}

func TestManagerResolveDefaultsToFirstRegistered(t *testing.T) {
	manager := newServerManager()
	first := NewBackendServer("lobby", "127.0.0.1", 25566, ForwardingNone)
	manager.Register(first)
	manager.Register(NewBackendServer("bedwars", "127.0.0.1", 25567, ForwardingNone))

	got, err := manager.Resolve("anything.example")
	if err != nil {
		t.Fatal(err)
	}
	if got != first {
		t.Fatalf("Resolve() = %v, want first registered server", got)
	}
}

func TestManagerResolveUsesPolicy(t *testing.T) {
	manager := newServerManager()
	manager.Register(NewBackendServer("lobby", "127.0.0.1", 25566, ForwardingNone))
	bedwars := NewBackendServer("bedwars", "127.0.0.1", 25567, ForwardingNone)
	manager.Register(bedwars)

	manager.SetPolicy(func(address string) *Server {
		return manager.Search(address)
	})

	got, err := manager.Resolve("BedWars\x00ignored")
	if err != nil {
		t.Fatal(err)
	}
	if got != bedwars {
		t.Fatalf("Resolve() = %v, want bedwars", got)
	}
}

func TestManagerResolveWithoutServers(t *testing.T) {
	manager := newServerManager()

	if _, err := manager.Resolve("lobby"); err == nil {
		t.Fatal("Resolve() = nil error, want error")
	}
}

func TestManagerResolvePolicyRejection(t *testing.T) {
	manager := newServerManager()
	manager.Register(NewBackendServer("lobby", "127.0.0.1", 25566, ForwardingNone))
	manager.SetPolicy(func(string) *Server {
		return nil
	})

	if _, err := manager.Resolve("lobby"); err == nil {
		t.Fatal("Resolve() = nil error, want policy rejection")
	}
}
