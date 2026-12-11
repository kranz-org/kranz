package port

import (
	"net"
	"os"
	"testing"
)

func TestWindowsCheckerFindsCurrentProcessListener(t *testing.T) {
	for _, address := range []string{"127.0.0.1:0", "[::1]:0"} {
		t.Run(address, func(t *testing.T) {
			listener, err := net.Listen("tcp", address)
			if err != nil {
				t.Fatal(err)
			}
			defer listener.Close()
			tcp := listener.Addr().(*net.TCPAddr)
			info, err := NewChecker().CheckPort(tcp.Port)
			if err != nil || info == nil || info.PID != os.Getpid() || info.Address != tcp.IP.String() || info.Process == "" {
				t.Fatalf("listener metadata = %#v, %v", info, err)
			}
			entries, err := NewListenerScanner().Snapshot(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			for _, row := range entries {
				if row.Port == tcp.Port && row.PID == os.Getpid() && row.Address == tcp.IP.String() {
					return
				}
			}
			t.Fatal("listener missing from Windows listener snapshot")
		})
	}
}
