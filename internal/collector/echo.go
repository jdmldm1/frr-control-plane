package collector

import (
	"context"
	"encoding/binary"
	"log"
	"net"
	"strconv"
	"sync"
	"time"
)

const (
	probeMagic = 0x46525250
	packetSize = 40
	queryFlag  = 1 << 31
)

type sessions struct {
	mu   sync.Mutex
	seen map[uint64]*sessionCount
}

type sessionCount struct {
	n    uint32
	last time.Time
}

func (s *sessions) record(id uint64, count bool) uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	c, ok := s.seen[id]
	if !ok {
		if len(s.seen) > 4096 {
			for k, v := range s.seen {
				if now.Sub(v.last) > time.Minute {
					delete(s.seen, k)
				}
			}
		}
		c = &sessionCount{}
		s.seen[id] = c
	}
	if count {
		c.n++
	}
	c.last = now
	return c.n
}

func ServeEcho(ctx context.Context, port int) error {
	var mu sync.Mutex
	bound := map[string]bool{}
	counts := &sessions{seen: map[uint64]*sessionCount{}}
	scan := func() error {
		addrs, err := net.InterfaceAddrs()
		if err != nil {
			return err
		}
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok || ipn.IP.IsLinkLocalUnicast() {
				continue
			}
			ip := ipn.IP.String()
			mu.Lock()
			done := bound[ip]
			mu.Unlock()
			if done {
				continue
			}
			// One socket per address: a wildcard socket would reply from another source address.
			pc, err := net.ListenPacket("udp", net.JoinHostPort(ip, strconv.Itoa(port)))
			if err != nil {
				log.Printf("echo listen %s: %v", ip, err)
				continue
			}
			mu.Lock()
			bound[ip] = true
			mu.Unlock()
			go func() {
				echo(ctx, pc, counts)
				mu.Lock()
				delete(bound, ip)
				mu.Unlock()
			}()
		}
		return nil
	}
	if err := scan(); err != nil {
		return err
	}
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			_ = scan()
		}
	}
}

func echo(ctx context.Context, pc net.PacketConn, counts *sessions) {
	go func() { <-ctx.Done(); _ = pc.Close() }()
	buf := make([]byte, 64)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			_ = pc.Close()
			return
		}
		if n < packetSize || binary.BigEndian.Uint32(buf) != probeMagic {
			continue
		}

		binary.BigEndian.PutUint64(buf[16:], uint64(time.Now().UnixNano()))
		query := binary.BigEndian.Uint32(buf[4:])&queryFlag != 0
		got := counts.record(binary.BigEndian.Uint64(buf[24:]), !query)
		binary.BigEndian.PutUint32(buf[32:], got)
		_, _ = pc.WriteTo(buf[:n], from)
	}
}
