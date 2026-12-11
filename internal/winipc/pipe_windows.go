// Package winipc provides current-user Windows named pipes.
package winipc

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"sync"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const prefix = `\\.\pipe\kranz-`

// CurrentUserSID returns the user SID of the process token.
var CurrentUserSID = sync.OnceValues(func() (*windows.SID, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, err
	}
	return user.User.Sid.Copy()
})

func CurrentUserHash() (string, error) {
	sid, err := CurrentUserSID()
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256([]byte(sid.String()))
	return hex.EncodeToString(hash[:6]), nil
}

func Endpoint(id string) (string, error) {
	userHash, err := CurrentUserHash()
	if err != nil {
		return "", err
	}
	return prefix + userHash + "-" + id, nil
}

func RandomEndpoint(purpose string) (string, error) {
	var id [16]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	return Endpoint(purpose + "-" + hex.EncodeToString(id[:]))
}

func Listen(endpoint string) (net.Listener, error) {
	sid, err := CurrentUserSID()
	if err != nil {
		return nil, err
	}
	return winio.ListenPipe(endpoint, &winio.PipeConfig{
		SecurityDescriptor: "D:P(A;;GA;;;" + sid.String() + ")",
		InputBufferSize:    64 * 1024,
		OutputBufferSize:   64 * 1024,
	})
}

func DialContext(ctx context.Context, endpoint string) (net.Conn, error) {
	if suffix, ok := strings.CutPrefix(endpoint, prefix); !ok || suffix == "" || strings.ContainsAny(suffix, `\/`) {
		return nil, fmt.Errorf("invalid local runtime pipe name")
	}
	return winio.DialPipeContext(ctx, endpoint)
}
