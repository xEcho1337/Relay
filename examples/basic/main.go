package main

import (
	"log/slog"

	"github.com/xEcho1337/fable/component"
	"github.com/xEcho1337/relay"
)

func main() {
	proxy := relay.New(relay.Options{
		OnlineMode: true,
	})

	server := relay.NewBackendServer("lobby", "127.0.0.1", 25566, relay.ForwardingBungeeCord)
	proxy.RegisterServer(server)

	// Route by handshake host; unmatched hosts fall back to the lobby.
	proxy.SetBackendPolicy(func(address string) *relay.Server {
		if len(proxy.Servers.List()) == 0 {
			return nil
		}

		return proxy.Servers.List()[0]
	})

	proxy.OnLogin(func(event *relay.LoginEvent) {
		if event.Username == "admin" {
			event.Deny(component.Text("That username is not allowed!"))
			return
		}

		event.Backend = server
		event.Username = "Test123"
	})

	if err := proxy.Bind(25565); err != nil {
		slog.Error("bind", "err", err)
	}
}
