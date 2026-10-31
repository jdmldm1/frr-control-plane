//go:build linux

package collector

import (
	"context"
	"encoding/binary"
	"errors"
	"math/rand/v2"
	"net"
	"syscall"
	"time"

	"frr-metrics/internal/model"
)

// Trace runs a UDP traceroute to dst (IPv4) toward the echo responder on
// port: TTL-exceeded ICMP from each router gives the hops, and the echo
// reply marks the destination. It needs a raw ICMP socket (root or
// CAP_NET_RAW). Each flow uses its own source port, so with ECMP the flows
// can take different paths.
func Trace(ctx context.Context, src, dst string, port, flows, maxHops int) ([]model.TraceFlow, error) {
	dstIP := net.ParseIP(dst).To4()
	if dstIP == nil {
		return nil, errors.New("traceroute supports IPv4 destinations")
	}
	icmp, err := net.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		return nil, err
	}
	defer icmp.Close()
	var out []model.TraceFlow
	for f := 0; f < flows && ctx.Err() == nil; f++ {
		flow, err := traceFlow(ctx, icmp.(*net.IPConn), net.ParseIP(src), dstIP, port, maxHops)
		if err != nil {
			return out, err
		}
		out = append(out, flow)
	}
	return out, nil
}

type traceAnswer struct {
	from    string
	reached bool
	at      time.Time
}

func traceFlow(ctx context.Context, icmp *net.IPConn, src, dst net.IP, port, maxHops int) (model.TraceFlow, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: src})
	if err != nil {
		if conn, err = net.ListenUDP("udp4", nil); err != nil {
			return model.TraceFlow{}, err
		}
	}
	defer conn.Close()
	srcPort := conn.LocalAddr().(*net.UDPAddr).Port
	flow := model.TraceFlow{SrcPort: srcPort}
	answers := make(chan traceAnswer, 16)
	stop := make(chan struct{})
	defer close(stop)

	// ICMP errors quote the original IP header + 8 bytes of UDP header:
	// match our source port and destination.
	go func() {
		buf := make([]byte, 1500)
		for {
			select {
			case <-stop:
				return
			default:
			}
			icmp.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			n, from, err := icmp.ReadFrom(buf)
			if err != nil {
				continue
			}
			m := buf[:n]
			if len(m) < 8+20+8 || (m[0] != 11 && m[0] != 3) {
				continue // not time-exceeded / unreachable
			}
			ip := m[8:]
			ihl := int(ip[0]&0x0f) * 4
			if len(ip) < ihl+8 || !net.IP(ip[16:20]).Equal(dst) {
				continue
			}
			if int(binary.BigEndian.Uint16(ip[ihl:])) != srcPort {
				continue
			}
			select {
			case answers <- traceAnswer{from: from.(*net.IPAddr).IP.String(), reached: m[0] == 3, at: time.Now()}:
			default:
			}
		}
	}()
	go func() {
		buf := make([]byte, 64)
		for {
			conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			n, _, err := conn.ReadFromUDP(buf)
			select {
			case <-stop:
				return
			default:
			}
			if err == nil && n >= packetSize && binary.BigEndian.Uint32(buf) == probeMagic {
				select {
				case answers <- traceAnswer{from: dst.String(), reached: true, at: time.Now()}:
				default:
				}
			}
		}
	}()

	raw, err := conn.SyscallConn()
	if err != nil {
		return flow, err
	}
	pkt := make([]byte, packetSize)
	binary.BigEndian.PutUint32(pkt, probeMagic)
	binary.BigEndian.PutUint64(pkt[24:], rand.Uint64())
	for ttl := 1; ttl <= maxHops && ctx.Err() == nil; ttl++ {
		var serr error
		raw.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TTL, ttl)
		})
		if serr != nil {
			return flow, serr
		}
		hop := model.TraceHop{TTL: ttl}
		for attempt := 0; attempt < 2 && hop.Address == ""; attempt++ {
			// Drop answers left over from the previous TTL.
			for len(answers) > 0 {
				<-answers
			}
			binary.BigEndian.PutUint32(pkt[4:], uint32(ttl))
			sent := time.Now()
			if _, err := conn.WriteToUDP(pkt, &net.UDPAddr{IP: dst, Port: port}); err != nil {
				return flow, err
			}
			select {
			case a := <-answers:
				hop.Address = a.from
				hop.RTTMs = float64(a.at.Sub(sent).Microseconds()) / 1000
				flow.Reached = a.reached
			case <-time.After(600 * time.Millisecond):
			case <-ctx.Done():
			}
		}
		flow.Hops = append(flow.Hops, hop)
		if flow.Reached {
			break
		}
	}
	return flow, nil
}
