package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Provider owns the RSA key and HTTP client used by one proxy. Keeping them per
// provider avoids process-wide mutable state.
type Provider struct {
	once   sync.Once
	key    *rsa.PrivateKey
	pubDER []byte
	keyErr error
	client *http.Client
}

// NewProvider creates an authentication provider with a lazy 2048-bit RSA key
// and a bounded HTTP client.
func NewProvider() *Provider {
	return &Provider{
		client: &http.Client{Timeout: 10 * time.Second},
	}
}

// KeyPair returns the proxy RSA key and its PKIX DER encoding. The key is
// generated on first use. 2048 bits remain compatible with Minecraft 1.7+
// clients; RSA responses are 256 bytes long.
func (p *Provider) KeyPair() (*rsa.PrivateKey, []byte, error) {
	p.once.Do(func() {
		p.key, p.keyErr = rsa.GenerateKey(rand.Reader, 2048)
		if p.keyErr != nil {
			return
		}
		p.pubDER, p.keyErr = x509.MarshalPKIXPublicKey(&p.key.PublicKey)
	})
	return p.key, p.pubDER, p.keyErr
}

// RandomToken returns the 16-byte verify token sent to the client.
func RandomToken() ([]byte, error) {
	token := make([]byte, 16)
	if _, err := rand.Read(token); err != nil {
		return nil, err
	}
	return token, nil
}

// ServerHash computes the session hash expected by Mojang:
// SHA1(serverId + secret + publicKeyDER) in Java hexadecimal format
// (two's complement, lowercase, no leading zeroes, '-' when negative).
func ServerHash(serverID string, secret, pub []byte) string {
	h := sha1.New()
	h.Write([]byte(serverID))
	h.Write(secret)
	h.Write(pub)
	sum := h.Sum(nil)

	negative := sum[0]&0x80 != 0
	var n *big.Int
	if negative {
		inverted := make([]byte, len(sum))
		for i, b := range sum {
			inverted[i] = ^b
		}
		n = new(big.Int).SetBytes(inverted)
		n.Add(n, big.NewInt(1))
	} else {
		n = new(big.Int).SetBytes(sum)
	}

	s := strings.TrimLeft(n.Text(16), "0")
	if s == "" {
		s = "0"
	}
	if negative {
		s = "-" + s
	}
	return s
}

type Property struct {
	Name      string `json:"name"`
	Value     string `json:"value"`
	Signature string `json:"signature,omitempty"`
}

type profile struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Properties []Property `json:"properties"`
}

// HasJoined asks the Mojang session server. A 200 response means the account
// is premium and returns its undashed UUID.
func (p *Provider) HasJoined(username, serverHash string) (string, error) {
	player, err := p.HasJoinedProfile(username, serverHash)
	if err != nil {
		return "", err
	}
	return player.ID, nil
}

// HasJoinedProfile asks the Mojang session server and returns the full profile
// including the player's properties.
func (p *Provider) HasJoinedProfile(username, serverHash string) (*Profile, error) {
	u := "https://sessionserver.mojang.com/session/minecraft/hasJoined?username=" +
		url.QueryEscape(username) + "&serverId=" + url.QueryEscape(serverHash)

	client := p.client
	if client == nil {
		client = http.DefaultClient
	}

	response, err := client.Get(u)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	body, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}

	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("mojang hasJoined: %s", response.Status)
	}

	var player profile
	if err := json.Unmarshal(body, &player); err != nil {
		return nil, err
	}

	if len(player.ID) != 32 {
		return nil, fmt.Errorf("mojang: bad profile id %q", player.ID)
	}

	return &Profile{
		ID:         player.ID,
		Name:       player.Name,
		Properties: player.Properties,
	}, nil
}

// Profile is the authenticated Mojang game profile.
type Profile struct {
	ID         string
	Name       string
	Properties []Property
}

// DashUUID converts "32hex" to "8-4-4-4-12" format.
func DashUUID(undashed string) string {
	return undashed[0:8] + "-" + undashed[8:12] + "-" + undashed[12:16] +
		"-" + undashed[16:20] + "-" + undashed[20:32]
}
