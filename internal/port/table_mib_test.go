package port

import (
	"encoding/binary"
	"testing"
)

func TestParseWindowsPortTables(t *testing.T) {
	for _, test := range []struct {
		name                string
		ipv6                bool
		rowSize, portOffset int
		protocol, address   string
	}{
		{"IPv4", false, 24, 8, "tcp", "127.0.0.1"},
		{"IPv6 link local", true, 56, 20, "tcp", "fe80::1%9"},
		{"IPv4 UDP", false, 12, 4, "udp", "127.0.0.1"},
		{"IPv6 UDP", true, 28, 20, "udp", "fe80::1%9"},
	} {
		t.Run(test.name, func(t *testing.T) {
			data := make([]byte, 4+test.rowSize)
			binary.LittleEndian.PutUint32(data, 1)
			row := data[4:]
			if test.ipv6 {
				row[0], row[1], row[15] = 0xfe, 0x80, 1
				binary.BigEndian.PutUint32(row[16:], 9)
			} else {
				offset := test.portOffset - 4
				row[offset], row[offset+3] = 127, 1
			}
			binary.BigEndian.PutUint16(row[test.portOffset:], 18080)
			binary.LittleEndian.PutUint32(row[test.rowSize-4:], 987)
			listeners, err := parseWindowsPortTable(data, test.protocol, test.ipv6)
			want := Listener{Protocol: test.protocol, Address: test.address, Port: 18080, PID: 987}
			if err != nil || len(listeners) != 1 || listeners[0] != want {
				t.Fatalf("parse returned %#v, %v, want %#v", listeners, err, want)
			}
			if _, err := parseWindowsPortTable(data[:len(data)-1], test.protocol, test.ipv6); err == nil {
				t.Fatal("truncated row accepted")
			}
		})
	}
}
