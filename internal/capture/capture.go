// Package capture reads and writes files with the packets that arrived, as pcap: the form that tcpdump and Wireshark
// read. A capture holds real addresses, so it is as private as the flows.
package capture

import (
	"net/netip"
	"time"
)

// Datagram is one UDP packet as it arrived. Data is good until the next one.
type Datagram struct {
	At       time.Time // the kernel's time
	From, To netip.AddrPort
	Data     []byte
}
