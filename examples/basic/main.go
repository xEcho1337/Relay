package main

import (
	"log/slog"

	"github.com/xEcho1337/fable/component"
	"github.com/xEcho1337/relay"
)

func main() {
	proxy := relay.New(relay.Options{
		OnlineMode:   true,
		IPForwarding: true,
	})

	server := relay.NewBackendServer("lobby", "127.0.0.1", 25566)
	proxy.SetBackendPolicy(func(address string) *relay.Server {
		return proxy.Servers.List()[0]
	})
	proxy.RegisterServer(server)

	proxy.OnLogin(func(event *relay.LoginEvent) {
		if event.Username == "admin" {
			event.Deny(component.Text("That username is not allowed!"))
			return
		}

		event.SetBackend()
		event.SetUsername("Test123")
	})

	if err := proxy.Bind(25565); err != nil {
		slog.Error("bind", "err", err)
	}
}
