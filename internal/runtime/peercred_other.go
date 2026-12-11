//go:build !darwin && !linux

package runtime

import "net"

// Windows enforces the current user's SID when a client opens the named pipe.
func verifyPeerUser(net.Conn) error {
	return nil
}
