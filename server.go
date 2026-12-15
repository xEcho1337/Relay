package relay

import (
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Server describes a backend Minecraft server reachable by the proxy.
type Server struct {
	Name string
	Host string
	Port uint16
}

// NewBackendServer creates a backend server. Host must not include the port.
func NewBackendServer(name, host string, port uint16) *Server {
	return &Server{Name: name, Host: host, Port: port}
}

// Address returns the dialable "host:port" address of the backend.
func (s *Server) Address() string {
	if s == nil {
		return ""
	}

	if _, _, err := net.SplitHostPort(s.Host); err == nil {
		return s.Host
	}

	return net.JoinHostPort(s.Host, strconv.Itoa(int(s.Port)))
}

// String returns a human-readable server description.
func (s *Server) String() string {
	if s == nil {
		return "<nil>"
	}

	return fmt.Sprintf("%s (%s)", s.Name, s.Address())
}

// ServerManager keeps the backends registered with a proxy. It is safe for
// concurrent use.
type ServerManager struct {
	mu      sync.RWMutex
	servers map[string]*Server
	policy  func(address string) *Server
}

// newServerManager creates an empty backend registry.
func newServerManager() *ServerManager {
	return &ServerManager{servers: make(map[string]*Server)}
}

// Register adds or replaces a backend, using its name as the routing key.
func (m *ServerManager) Register(server *Server) {
	if m == nil || server == nil {
		return
	}

	name := normalize(server.Name)
	if name == "" {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.servers == nil {
		m.servers = make(map[string]*Server)
	}
	m.servers[name] = server
}

// Unregister removes a backend by name.
func (m *ServerManager) Unregister(server *Server) {
	if m == nil || server == nil {
		return
	}

	name := normalize(server.Name)
	if name == "" {
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.servers, name)
}

// Search looks up a backend by name. It returns nil when no backend matches.
func (m *ServerManager) Search(name string) *Server {
	if m == nil {
		return nil
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.servers[normalize(name)]
}

// List returns the registered backends sorted by name.
func (m *ServerManager) List() []*Server {
	if m == nil {
		return nil
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	out := make([]*Server, 0, len(m.servers))
	for _, server := range m.servers {
		out = append(out, server)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Name < out[j].Name
	})
	return out
}

// Count returns the number of registered backends.
func (m *ServerManager) Count() int {
	if m == nil {
		return 0
	}

	m.mu.RLock()
	defer m.mu.RUnlock()
	return len(m.servers)
}

// Resolve maps the host name sent in the client handshake to a backend
// address. A proxy with a single backend forwards everything to it.
func (m *ServerManager) Resolve(host string) (*Server, error) {
	if m == nil {
		return nil, fmt.Errorf("no backend server was specified")
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if len(m.servers) == 1 {
		for _, server := range m.servers {
			return server, nil
		}
	}

	if server, ok := m.servers[normalize(host)]; ok {
		return server, nil
	}

	return nil, fmt.Errorf("no backend server was specified for %q", host)
}

// normalize strips the forwarding payload and normalizes a host name. Clients
// may append NUL-delimited BungeeCord fields to the handshake address.
func normalize(value string) string {
	if i := strings.IndexByte(value, 0); i >= 0 {
		value = value[:i]
	}
	return strings.ToLower(strings.TrimSuffix(strings.TrimSpace(value), "."))
}
