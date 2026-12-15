package packets

import (
	"crypto/hmac"
	"crypto/sha256"
)

func signHMAC(secret, data []byte) []byte {
	mac := hmac.New(sha256.New, secret)
	mac.Write(data)
	return mac.Sum(nil)
}
