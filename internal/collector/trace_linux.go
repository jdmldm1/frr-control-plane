//go:build linux

package collector

import (
	"context"
	"encoding/binary"
	"errors"
	"frr-control-plane/internal/model"
	// nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used - packet payload filler, not a secret
	"math/rand/v2"
	"net"
	"syscall"
	"time"
)

func Trace(ctx context.Context, src, dst string, port, flows, maxHops int) ([]model.TraceFlow, error) {
	dstIP := net.ParseIP(dst).To4()
	if dstIP == nil {
		return nil, errors.New("traceroute supports IPv4 destinations")
	}
	icmp, err := net.ListenPacket("ip4:icmp", "0.0.0.0")
	if err != nil {
		return nil, err
	}
	defer func() { _ = icmp.Close() }()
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
	defer func() { _ = conn.Close() }()
	srcPort := conn.LocalAddr().(*net.UDPAddr).Port
	flow := model.TraceFlow{SrcPort: srcPort}
	answers := make(chan traceAnswer, 16)
	stop := make(chan struct{})
	defer close(stop)

	go func() {
		buf := make([]byte, 1500)
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = icmp.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
			n, from, err := icmp.ReadFrom(buf)
			if err != nil {
				continue
			}
			m := buf[:n]
			if len(m) < 8+20+8 || (m[0] != 11 && m[0] != 3) {
				continue
			}
			// ICMP errors quote the original IP header plus 8 bytes of UDP header.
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
			_ = conn.SetReadDeadline(time.Now().Add(200 * time.Millisecond))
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
	binary.BigEndian.PutUint64(pkt[24:], rand.Uint64()) // #nosec G404 -- packet payload filler, not a secret
	for ttl := 1; ttl <= maxHops && ctx.Err() == nil; ttl++ {
		var serr error
		_ = raw.Control(func(fd uintptr) {
			serr = syscall.SetsockoptInt(int(fd), syscall.IPPROTO_IP, syscall.IP_TTL, ttl)
		})
		if serr != nil {
			return flow, serr
		}
		hop := model.TraceHop{TTL: ttl}
		for attempt := 0; attempt < 2 && hop.Address == ""; attempt++ {

			for len(answers) > 0 {
				<-answers
			}
			binary.BigEndian.PutUint32(pkt[4:], uint32(ttl)) // #nosec G115 -- TTL is at most traceMaxHops (12)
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
