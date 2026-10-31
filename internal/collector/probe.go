package collector

import (
	"context"
	"encoding/binary"
	"log"
	"math"
	"math/rand/v2"
	"net"
	"strconv"
	"sync"
	"time"

	"frr-metrics/internal/model"
)

// Probing uses a tiny UDP echo protocol: every agent runs an echo responder,
// and peers measure round-trip time, one-way delay, jitter and loss against
// it. Unlike ICMP this needs no raw-socket privileges and traverses the same
// routed path (and netem impairments) as real UDP traffic.
//
// Packet layout (big endian, 40 bytes):
//
//	0  magic u32
//	4  seq u32 (queryFlag set = status query, not counted)
//	8  sender send time, ns u64
//	16 responder receive time, ns u64 (filled in by the responder)
//	24 session u64 (random per probe run)
//	32 count u32 (filled in: data packets the responder got for this session)
//	36 reserved
//
// The responder's count separates forward loss (packets that never reached
// it) from reverse loss (replies that never came back).
const (
	probeMagic = 0x46525250 // "FRRP"
	packetSize = 40
	queryFlag  = 1 << 31
)

// sessions counts received data packets per probe session.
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
		if len(s.seen) > 4096 { // forget sessions idle for a minute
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

// ServeEcho answers probe packets on port until ctx is done. It binds one
// socket per local IP address (rescanning for new ones) instead of a
// wildcard socket, so every reply leaves from exactly the address that was
// probed. With a wildcard socket the kernel may pick another source address,
// which breaks conntrack/NAT matching and the prober's reply filtering.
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
				delete(bound, ip) // address went away; rebind if it returns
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
			scan()
		}
	}
}

func echo(ctx context.Context, pc net.PacketConn, counts *sessions) {
	go func() { <-ctx.Done(); pc.Close() }()
	buf := make([]byte, 64)
	for {
		n, from, err := pc.ReadFrom(buf)
		if err != nil {
			pc.Close()
			return
		}
		if n < packetSize || binary.BigEndian.Uint32(buf) != probeMagic {
			continue
		}
		// Stamp our receive time so the prober can derive one-way delay.
		binary.BigEndian.PutUint64(buf[16:], uint64(time.Now().UnixNano()))
		query := binary.BigEndian.Uint32(buf[4:])&queryFlag != 0
		got := counts.record(binary.BigEndian.Uint64(buf[24:]), !query)
		binary.BigEndian.PutUint32(buf[32:], got)
		pc.WriteTo(buf[:n], from)
	}
}

// Prober measures latency, jitter and loss to a set of addresses.
type Prober struct {
	Port     int
	Count    int           // packets per probe
	Spacing  time.Duration // gap between packets
	Timeout  time.Duration // wait for stragglers after the last send
	SourceIP string        // optional IPv4 source address (e.g. the loopback)
	// SourceIP6 is the optional IPv6 source address.
	SourceIP6 string
	// NoOneWay disables one-way delay (e.g. when clocks are known to be unsynced).
	NoOneWay bool
	// LinkSources maps a target to the source address to use for it: for a
	// direct neighbor, the local address on that link, so the reply comes
	// back over the same link instead of the routed path to the loopback.
	LinkSources map[string]string
}

// ProbeAll probes every address concurrently. targets maps address -> kind.
func (p Prober) ProbeAll(ctx context.Context, targets map[string]string) []model.Probe {
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out []model.Probe
	)
	for addr, kind := range targets {
		wg.Add(1)
		go func(addr, kind string) {
			defer wg.Done()
			r := p.probe(ctx, addr)
			r.Kind = kind
			mu.Lock()
			out = append(out, r)
			mu.Unlock()
		}(addr, kind)
	}
	wg.Wait()
	return out
}

func (p Prober) probe(ctx context.Context, addr string) model.Probe {
	res := model.Probe{Address: addr, Sent: p.Count, LossPct: 100}
	ip := net.ParseIP(addr)
	if ip == nil {
		return res
	}
	raddr := &net.UDPAddr{IP: ip, Port: p.Port}
	src := p.SourceIP
	if s, ok := p.LinkSources[addr]; ok {
		src = s
	} else if ip.To4() == nil {
		src = p.SourceIP6
	}
	var laddr *net.UDPAddr
	if src != "" {
		laddr = &net.UDPAddr{IP: net.ParseIP(src)}
	}
	// Unconnected socket, so a reply is accepted whatever local address it
	// arrives on; packets are matched by magic, session and sequence instead.
	conn, err := net.ListenUDP("udp", laddr)
	if err != nil {
		// The source address may not exist locally; fall back to any address.
		if conn, err = net.ListenUDP("udp", nil); err != nil {
			return res
		}
	}
	defer conn.Close()

	session := rand.Uint64()
	// Per packet: round-trip time and forward (one-way) delay, -1 = no reply.
	rtts := make([]float64, p.Count)
	fwds := make([]float64, p.Count)
	for i := range rtts {
		rtts[i], fwds[i] = -1, -1
	}
	var arrived uint32 // highest responder count seen
	answered := false
	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			now := time.Now().UnixNano()
			if n < packetSize || binary.BigEndian.Uint32(buf) != probeMagic || binary.BigEndian.Uint64(buf[24:]) != session {
				continue
			}
			answered = true
			arrived = max(arrived, binary.BigEndian.Uint32(buf[32:]))
			seq := binary.BigEndian.Uint32(buf[4:])
			if seq&queryFlag != 0 {
				continue
			}
			sent := int64(binary.BigEndian.Uint64(buf[8:]))
			recv := int64(binary.BigEndian.Uint64(buf[16:]))
			if i := int(seq); i < len(rtts) && rtts[i] < 0 {
				rtts[i] = float64(now-sent) / 1e6
				fwds[i] = float64(recv-sent) / 1e6
			}
		}
	}()

	pkt := make([]byte, packetSize)
	binary.BigEndian.PutUint32(pkt, probeMagic)
	binary.BigEndian.PutUint64(pkt[24:], session)
	send := func(seq uint32) {
		binary.BigEndian.PutUint32(pkt[4:], seq)
		binary.BigEndian.PutUint64(pkt[8:], uint64(time.Now().UnixNano()))
		conn.WriteToUDP(pkt, raddr)
	}
	for i := 0; i < p.Count && ctx.Err() == nil; i++ {
		send(uint32(i))
		time.Sleep(p.Spacing)
	}
	// Status queries fetch the responder's final count even if the last
	// data replies were lost.
	for q := 0; q < 3 && ctx.Err() == nil; q++ {
		time.Sleep(p.Spacing)
		send(queryFlag | uint32(q))
	}
	conn.SetReadDeadline(time.Now().Add(p.Timeout))
	<-done

	var got []float64
	var fwdSum float64
	synced := true
	for i, r := range rtts {
		if r < 0 {
			continue
		}
		got = append(got, r)
		// A one-way sample outside 0..RTT means the clocks disagree.
		if fwds[i] < 0 || fwds[i] > r {
			synced = false
		}
		fwdSum += fwds[i]
	}
	res.Received = len(got)
	res.LossPct = 100 * float64(p.Count-len(got)) / float64(p.Count)
	if answered {
		fwdRecv := min(int(arrived), p.Count)
		fl := 100 * float64(p.Count-fwdRecv) / float64(p.Count)
		res.ForwardLossPct = &fl
		if fwdRecv > 0 {
			rl := 100 * float64(max(fwdRecv-len(got), 0)) / float64(fwdRecv)
			res.ReverseLossPct = &rl
		}
	}
	if len(got) == 0 {
		return res
	}
	var sum, jit float64
	for i, r := range got {
		sum += r
		if i > 0 {
			jit += math.Abs(r - got[i-1])
		}
	}
	res.LatencyMs = round2(sum / float64(len(got)))
	if len(got) > 1 {
		res.JitterMs = round2(jit / float64(len(got)-1))
	}
	res.Clock = "unsynced"
	if synced {
		res.Clock = "synced"
		if !p.NoOneWay {
			f := round2(fwdSum / float64(len(got)))
			res.ForwardMs = &f
		}
	}
	return res
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }
