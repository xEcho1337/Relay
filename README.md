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
        OnlineMode:   true,
        IPForwarding: true,
    })

    server := relay.NewBackendServer("lobby", "127.0.0.1", 25566)
    proxy.RegisterServer(server)

    proxy.OnLogin(func(event *relay.LoginEvent) {
        if event.Username == "Notch" {
            event.Deny(component.Text("Username is blacklisted!"))
            return
        }
        event.SetUsername("Test123")
    })

    if err := proxy.Bind(25565); err != nil {
        slog.Error("bind", "err", err)
    }
}
```

Players can be looked up and kicked through the live session:

```go
player := proxy.FindPlayer("Steve")
if player != nil {
    player.Kick("<red>Bye</red>")
}
```

`FindPlayer` returns a handle bound to that specific connection. If the player
reconnects, an old handle cannot kick the new session.

## Configuration

Configuration is supplied when the proxy is created and is immutable
afterwards:

```go
proxy := relay.New(relay.Options{
    OnlineMode:       true,
    IPForwarding:     true,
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
