# Relay

Go library to write your own Minecraft proxy.

Relay is not a production-ready proxy you can start. It is a library that
handles the boring parts of a Minecraft proxy so you can build your own on top
of it.

## Table of Contents

- [Requirements](#requirements)
- [Install](#install)
- [Usage](#usage)
- [Configuration](#configuration)
- [Development](#development)
- [Contributing](#contributing)
- [License](#license)

## Requirements

- Go 1.27 or newer

## Install

```bash
go get github.com/xEcho1337/relay
```

## Usage

```go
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

    proxy.OnLogin(func(event *relay.LoginEvent) {
        if event.Username == "Notch" {
            event.Deny(component.Text("Username is blacklisted!"))
            return
        }
        event.Username = "Test123"
    })

    if err := proxy.Bind(25565); err != nil {
        slog.Error("bind", "err", err)
    }
}
```

Players can be looked up, kicked and moved to another backend:

```go
player := proxy.FindPlayer("Steve")
if player != nil {
    player.Forward(bedwarsServer)
    player.Kick("<red>Bye</red>")
}
```

`FindPlayer` returns a handle bound to that specific connection. If the player
reconnects, an old handle cannot kick or forward the new session.

Backends are registered on the proxy and chosen by a policy. The default
policy selects the first registered server; a custom policy receives the
address sent in the handshake:

```go
proxy.RegisterServer(relay.NewBackendServer("lobby", "127.0.0.1", 25566, relay.ForwardingBungeeCord))
proxy.RegisterServer(relay.NewBackendServer("bedwars", "127.0.0.1", 25567, relay.ForwardingBungeeCord))

proxy.SetBackendPolicy(func(address string) *relay.Server {
    if server := proxy.SearchServer(address); server != nil {
        return server
    }

    return proxy.Servers.List()[0]
})
```

Login handlers can change the selection by assigning `event.Backend`;
handshake handlers use `SetBackend`. Both accept a `*relay.Server`.

Player data forwarding is configured per server:

```go
lobby := relay.NewBackendServer("lobby", "127.0.0.1", 25566, relay.ForwardingBungeeCord)

velocity := relay.NewBackendServer("bedwars", "127.0.0.1", 25567, relay.ForwardingVelocity)
velocity.ForwardingSecret = "shared-secret"

proxy.RegisterServer(lobby)
proxy.RegisterServer(velocity)
```

The proxy handles login compression transparently on both sides and supports
server switching for pre-1.20.2 clients and the modern configuration flow.

Status and ping can be answered by the proxy itself:

```go
proxy.SetStatusProvider(func(request relay.StatusRequest) *relay.ServerStatus {
    return &relay.ServerStatus{
        VersionName:   "My Proxy",
        Motd:          "<green>Welcome!</green>",
        MaxPlayers:    100,
        OnlinePlayers: -1, // current tracked players
    }
})
```

Passing a non-nil provider (or `Options.Status`) answers status requests
locally; returning nil from a provider forwards that request to a backend.

## Configuration

Configuration is supplied when the proxy is created and is immutable
afterwards:

```go
proxy := relay.New(relay.Options{
    OnlineMode:       true,
    Status:           nil,
    Messages:         relay.DefaultMessages(),
    HandshakeTimeout: relay.DefaultHandshakeTimeout,
    BackendTimeout:   relay.DefaultBackendTimeout,
    IdleTimeout:      relay.DefaultIdleTimeout,
})
```

Use `relay.DefaultOptions()` as a starting point and override only the fields
you need. Empty messages and zero durations are normalized to their defaults; a
negative `IdleTimeout` disables the idle limit.

`Proxy.Stop()` closes the listener, disconnects active sessions and waits for
their handlers to exit.

## Development

The library lives in a single public package, `relay`, in the repository root.
Only protocol, crypto and Mojang authentication details are under `internal/`.

```bash
go build ./...
go vet ./...
go test -race ./...
```

The runnable example is in [`examples/basic`](examples/basic/main.go).

## Contributing

Open an issue for bugs or design proposals. For code changes, include focused
tests where behavior changes, keep public APIs small, and explain compatibility
implications for Minecraft 1.7 through the latest supported release.

## License

Relay is licensed under the Apache License 2.0.
