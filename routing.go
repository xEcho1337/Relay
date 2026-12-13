package relay

import (
	"crypto/md5"
	"fmt"
	"net"
)

// offlineUUID generates the vanilla offline-mode UUID (v3 MD5 of
// "OfflinePlayer:" plus the username), with dashes.
func offlineUUID(name string) string {
	sum := md5.Sum([]byte("OfflinePlayer:" + name))
	sum[6] = (sum[6] & 0x0f) | 0x30
	sum[8] = (sum[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

func clientIP(conn net.Conn) string {
	if conn == nil {
		return ""
	}

	remote := conn.RemoteAddr()
	if remote == nil {
		return ""
	}
	if addr, ok := remote.(*net.TCPAddr); ok {
		return addr.IP.String()
	}
	if host, _, err := net.SplitHostPort(remote.String()); err == nil {
		return host
	}
	return remote.String()
}
