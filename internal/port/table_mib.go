package port

import (
	"encoding/binary"
	"errors"
	"net"
	"strconv"
)

func parseWindowsPortTable(data []byte, protocol string, ipv6 bool) ([]Listener, error) {
	if len(data) < 4 {
		return nil, errors.New("truncated Windows listener table")
	}
	// All MIB owner-PID rows use four-byte alignment. Addresses and ports
	// are in network byte order even though counts and PIDs are host order.
	rowSize, addressOffset, addressSize, portOffset := 24, 4, 4, 8
	if ipv6 {
		rowSize, addressOffset, addressSize, portOffset = 56, 0, 16, 20
	}
	if protocol == "udp" {
		rowSize, addressOffset, portOffset = 12, 0, 4
		if ipv6 {
			rowSize, portOffset = 28, 20
		}
	}
	count := uint64(binary.LittleEndian.Uint32(data))
	if count > uint64((len(data)-4)/rowSize) {
		return nil, errors.New("truncated Windows listener rows")
	}
	listeners := make([]Listener, 0, int(count))
	for i := 0; i < int(count); i++ {
		start := 4 + i*rowSize
		row := data[start : start+rowSize]
		number := int(binary.BigEndian.Uint16(row[portOffset:]))
		pid := int(binary.LittleEndian.Uint32(row[rowSize-4:]))
		if number == 0 || pid == 0 {
			continue
		}
		address := net.IP(row[addressOffset : addressOffset+addressSize]).String()
		if ipv6 {
			scope := binary.BigEndian.Uint32(row[16:20])
			if scope != 0 {
				address += "%" + strconv.FormatUint(uint64(scope), 10)
			}
		}
		listeners = append(listeners, Listener{Protocol: protocol, Address: address, Port: number, PID: pid})
	}
	return listeners, nil
}
