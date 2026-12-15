package relay

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/subtle"
	"log/slog"
	"net"

	"github.com/xEcho1337/relay/internal/auth"
	"github.com/xEcho1337/relay/internal/network/crypt"
	"github.com/xEcho1337/relay/internal/network/packets"
)

// authenticateOnline performs the premium login flow: EncryptionRequest,
// EncryptionResponse, token verification, AES-CFB8 and Mojang hasJoined
// verification. The RSA key and HTTP client belong to the proxy, not to the
// process.
func (s *session) authenticateOnline() (net.Conn, string, bool) {
	provider := s.opts.auth
	if provider == nil {
		slog.Error("relay: authentication provider is missing")
		return nil, "", false
	}

	key, pubDER, err := provider.KeyPair()
	if err != nil {
		slog.Error("relay: rsa key", "err", err)
		return nil, "", false
	}

	token, err := auth.RandomToken()
	if err != nil {
		slog.Error("relay: verify token", "err", err)
		return nil, "", false
	}

	if err := packets.WriteEncryptionRequest(s.client, &packets.EncryptionRequest{
		ServerID:    "",
		PublicKey:   pubDER,
		VerifyToken: token,
	}, s.handshake.Protocol); err != nil {
		slog.Error("relay: encryption request", "addr", s.remoteAddr(), "err", err)
		return nil, "", false
	}

	if !s.setReadDeadline(s.opts.HandshakeTimeout) {
		return nil, "", false
	}

	response, err := packets.ReadEncryptionResponse(s.client)
	if err != nil {
		slog.Error("relay: encryption response", "addr", s.remoteAddr(), "err", err)
		return nil, "", false
	}

	secret, err := rsa.DecryptPKCS1v15(rand.Reader, key, response.SharedSecretEncrypted)
	if err != nil || len(secret) != 16 {
		slog.Warn("relay: bad shared secret", "addr", s.remoteAddr(), "err", err)
		_ = writeMiniDisconnect(s.client, s.opts.Messages.UsernameVerificationFailed)
		return nil, "", false
	}

	decryptedToken, err := rsa.DecryptPKCS1v15(rand.Reader, key, response.VerifyTokenEncrypted)
	if err != nil || subtle.ConstantTimeCompare(decryptedToken, token) != 1 {
		slog.Warn("relay: bad verify token", "addr", s.remoteAddr())
		_ = writeMiniDisconnect(s.client, s.opts.Messages.UsernameVerificationFailed)
		return nil, "", false
	}

	profile, err := provider.HasJoinedProfile(s.login.Username, auth.ServerHash("", secret, pubDER))
	if err != nil {
		slog.Info("relay: hasJoined failed", "username", s.login.Username, "err", err)
		_ = writeMiniDisconnect(s.client, s.opts.Messages.UsernameVerificationFailed)
		return nil, "", false
	}

	encrypted, err := crypt.NewConn(s.client, secret)
	if err != nil {
		slog.Error("relay: enable encryption", "addr", s.remoteAddr(), "err", err)
		return nil, "", false
	}

	uuid := auth.DashUUID(profile.ID)
	s.properties = profile.Properties
	slog.Info("relay: authenticated", "username", s.login.Username, "uuid", uuid)
	return encrypted, uuid, true
}
