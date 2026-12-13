package relay

import "testing"

func TestManagerRegisterSearchUnregister(t *testing.T) {
	manager := newServerManager()
	lobby := NewBackendServer("Lobby", "127.0.0.1", 25566)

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

func TestManagerResolveSingleServer(t *testing.T) {
	manager := newServerManager()
	manager.Register(NewBackendServer("lobby", "127.0.0.1", 25566))

	got, err := manager.Resolve("anything.example")
	if err != nil {
		t.Fatal(err)
	}
	if want := "127.0.0.1:25566"; got != want {
		t.Fatalf("Resolve() = %q, want %q", got, want)
	}
}

func TestManagerResolveByName(t *testing.T) {
	manager := newServerManager()
	manager.Register(NewBackendServer("lobby", "127.0.0.1", 25566))
	manager.Register(NewBackendServer("bedwars", "127.0.0.1", 25567))

	got, err := manager.Resolve("BedWars\x00ignored")
	if err != nil {
		t.Fatal(err)
	}
	if want := "127.0.0.1:25567"; got != want {
		t.Fatalf("Resolve() = %q, want %q", got, want)
	}
}
