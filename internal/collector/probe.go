package collector

import (
	"context"
	"encoding/binary"
	"math"
	// nosemgrep: go.lang.security.audit.crypto.math_random.math-random-used - probe session ids, not secrets
	"math/rand/v2"
	"net"
	"sync"
	"time"

	"frr-control-plane/internal/model"
)

const statusQueries = 3

type Prober struct {
	Port        int
	Count       int
	Spacing     time.Duration
	Timeout     time.Duration
	SourceIP    string
	SourceIP6   string
	NoOneWay    bool
	LinkSources map[string]string
}

type exchange struct {
	rtt, forward []float64
	answered     bool
	arrived      uint32
}

func (p Prober) ProbeAll(ctx context.Context, targets map[string]string) []model.Probe {
	var (
		mu  sync.Mutex
		wg  sync.WaitGroup
		out []model.Probe
	)
	for addr, kind := range targets {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result := p.probe(ctx, addr)
			result.Kind = kind
			mu.Lock()
			out = append(out, result)
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func (p Prober) probe(ctx context.Context, addr string) model.Probe {
	result := model.Probe{Address: addr, Sent: p.Count, LossPct: 100}
	ip := net.ParseIP(addr)
	if ip == nil {
		return result
	}
	conn, err := listenFrom(p.sourceFor(addr, ip))
	if err != nil {
		return result
	}
	defer func() { _ = conn.Close() }()
	return p.summarize(result, p.exchange(ctx, conn, &net.UDPAddr{IP: ip, Port: p.Port}))
}

func (p Prober) sourceFor(addr string, ip net.IP) string {
	if src, ok := p.LinkSources[addr]; ok {
		return src
	}
	if ip.To4() == nil {
		return p.SourceIP6
	}
	return p.SourceIP
}

// Unconnected, so replies are accepted whatever local address they arrive on.
func listenFrom(src string) (*net.UDPConn, error) {
	if src != "" {
		if conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP(src)}); err == nil {
			return conn, nil
		}
	}
	return net.ListenUDP("udp", nil)
}

func (p Prober) exchange(ctx context.Context, conn *net.UDPConn, target *net.UDPAddr) *exchange {
	session := rand.Uint64() // #nosec G404 -- probe session id, not a secret
	x := &exchange{rtt: make([]float64, p.Count), forward: make([]float64, p.Count)}
	for i := range x.rtt {
		x.rtt[i], x.forward[i] = -1, -1
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		buf := make([]byte, 64)
		for {
			n, err := conn.Read(buf)
			if err != nil {
				return
			}
			x.receive(buf[:n], session, time.Now().UnixNano())
		}
	}()

	packet := make([]byte, packetSize)
	binary.BigEndian.PutUint32(packet, probeMagic)
	binary.BigEndian.PutUint64(packet[24:], session)
	send := func(seq uint32) {
		binary.BigEndian.PutUint32(packet[4:], seq)
		binary.BigEndian.PutUint64(packet[8:], uint64(time.Now().UnixNano()))
		_, _ = conn.WriteToUDP(packet, target)
	}
	for i := 0; i < p.Count && ctx.Err() == nil; i++ {
		send(uint32(i))
		time.Sleep(p.Spacing)
	}
	// Status queries fetch the responder's final count even if the last replies were lost.
	for q := 0; q < statusQueries && ctx.Err() == nil; q++ {
		time.Sleep(p.Spacing)
		send(queryFlag | uint32(q))
	}
	_ = conn.SetReadDeadline(time.Now().Add(p.Timeout))
	<-done
	return x
}

func (x *exchange) receive(packet []byte, session uint64, now int64) {
	if len(packet) < packetSize || binary.BigEndian.Uint32(packet) != probeMagic || binary.BigEndian.Uint64(packet[24:]) != session {
		return
	}
	x.answered = true
	x.arrived = max(x.arrived, binary.BigEndian.Uint32(packet[32:]))
	seq := binary.BigEndian.Uint32(packet[4:])
	if seq&queryFlag != 0 || int(seq) >= len(x.rtt) || x.rtt[seq] >= 0 {
		return
	}
	sent := int64(binary.BigEndian.Uint64(packet[8:]))      // #nosec G115 -- nanosecond timestamps written by our own prober
	received := int64(binary.BigEndian.Uint64(packet[16:])) // #nosec G115 -- nanosecond timestamps written by our own prober
	x.rtt[seq] = float64(now-sent) / 1e6
	x.forward[seq] = float64(received-sent) / 1e6
}

func percent(part, whole int) float64 { return 100 * float64(part) / float64(whole) }

func (p Prober) summarize(result model.Probe, x *exchange) model.Probe {
	var rtts, forwards []float64
	synced := true
	for i, rtt := range x.rtt {
		if rtt < 0 {
			continue
		}
		rtts, forwards = append(rtts, rtt), append(forwards, x.forward[i])
		// A one-way sample outside 0..RTT means the two clocks disagree.
		if x.forward[i] < 0 || x.forward[i] > rtt {
			synced = false
		}
	}
	result.Received = len(rtts)
	result.LossPct = percent(p.Count-len(rtts), p.Count)
	if x.answered {
		reached := min(int(x.arrived), p.Count)
		forwardLoss := percent(p.Count-reached, p.Count)
		result.ForwardLossPct = &forwardLoss
		if reached > 0 {
			reverseLoss := percent(max(reached-len(rtts), 0), reached)
			result.ReverseLossPct = &reverseLoss
		}
	}
	if len(rtts) == 0 {
		return result
	}
	result.LatencyMs, result.JitterMs = round2(average(rtts)), round2(jitter(rtts))
	result.Clock = "unsynced"
	if synced {
		result.Clock = "synced"
		if !p.NoOneWay {
			oneWay := round2(average(forwards))
			result.ForwardMs = &oneWay
		}
	}
	return result
}

func average(xs []float64) float64 {
	sum := 0.0
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

func jitter(xs []float64) float64 {
	if len(xs) < 2 {
		return 0
	}
	sum := 0.0
	for i := 1; i < len(xs); i++ {
		sum += math.Abs(xs[i] - xs[i-1])
	}
	return sum / float64(len(xs)-1)
}

func round2(f float64) float64 { return math.Round(f*100) / 100 }
