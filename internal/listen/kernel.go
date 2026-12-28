package listen

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"github.com/robert-patrick-texas/flo/internal/model"
)

// Options of a socket that the package syscall does not name.
const (
	soMemInfo = 55 // numbers of 32 bits: granted buffer at 1, dropped packets at 8
	soCookie  = 57 // a number that no other socket has until the next start of the kernel
)

type socketMemory struct{ granted, drops uint32 }

func option(c *net.UDPConn, name uintptr, into unsafe.Pointer, size uint32) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	var failed syscall.Errno
	err = raw.Control(func(fd uintptr) {
		_, _, failed = syscall.Syscall6(syscall.SYS_GETSOCKOPT, fd, syscall.SOL_SOCKET, name, uintptr(into), uintptr(unsafe.Pointer(&size)), 0)
	})
	return err == nil && failed == 0
}

func memory(c *net.UDPConn) socketMemory {
	var m [9]uint32
	option(c, soMemInfo, unsafe.Pointer(&m), uint32(unsafe.Sizeof(m)))
	return socketMemory{granted: m[1], drops: m[8]}
}

func cookie(c *net.UDPConn) (id uint64) {
	option(c, soCookie, unsafe.Pointer(&id), uint32(unsafe.Sizeof(id)))
	return id
}

// waits says whether the kernel holds a packet now. It leaves the packet there.
func waits(c *net.UDPConn) (there bool) {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	err = raw.Read(func(fd uintptr) bool {
		_, _, failed := syscall.Recvfrom(int(fd), make([]byte, 1), syscall.MSG_PEEK|syscall.MSG_DONTWAIT)
		there = failed == nil
		return true // the answer is there, so nothing waits for a packet
	})
	return err == nil && there
}

// arrival gives the time when the kernel got a packet. A packet that waited during a restart keeps its own time.
func arrival(control []byte) time.Time {
	list, err := syscall.ParseSocketControlMessage(control)
	if err != nil {
		return time.Now()
	}
	for _, m := range list {
		if m.Header.Level != syscall.SOL_SOCKET || len(m.Data) < 16 {
			continue
		}
		sec, part := int64(binary.NativeEndian.Uint64(m.Data)), int64(binary.NativeEndian.Uint64(m.Data[8:]))
		switch m.Header.Type {
		case syscall.SO_TIMESTAMPNS:
			return time.Unix(sec, part)
		case syscall.SO_TIMESTAMP: // systemd asked for it, in millionths
			return time.Unix(sec, part*1000)
		}
	}
	return time.Now()
}

// Drops gives the packets that found the buffer full since the last call. The kernel counts them for each socket, also
// while flod does not run.
func (s *Sockets) Drops() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	lately := uint64(0)
	for _, c := range s.conns {
		id, now := cookie(c), memory(c).drops
		lately += uint64(now - s.before[id]) // the counter begins again after 2^32, and so does the difference
		s.before[id] = now
	}
	return lately
}

const dropsFile = "sockets.json"

// Load reads which drops an earlier flod has counted already, and Save writes it. Without the file all of them count.
func (s *Sockets) Load(directory string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data, err := os.ReadFile(filepath.Join(directory, dropsFile))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	old := map[uint64]uint32{}
	if json.Unmarshal(data, &old) != nil {
		return
	}
	for _, c := range s.conns {
		if id := cookie(c); old[id] <= memory(c).drops {
			s.before[id] = old[id]
		}
	}
}

func (s *Sockets) Save(directory string) error {
	s.mu.Lock()
	data, err := json.Marshal(s.before)
	s.mu.Unlock()
	if err != nil {
		return err
	}
	return model.WriteFile(filepath.Join(directory, dropsFile), data, 0o640)
}
