//go:build linux

package collector

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"syscall"
	"time"
	"unsafe"
)

// Netlink multicast groups (linux/rtnetlink.h).
const (
	rtmgrpLink      = 0x1
	rtmgrpIPv4Route = 0x40
	rtmgrpIPv6Route = 0x400
)

// WatchKernel streams kernel routing-table and link changes from netlink as
// they happen, so route convergence can be timed to the millisecond rather
// than to the polling interval. It returns when ctx is done or on error.
func WatchKernel(ctx context.Context, emit func(KernelEvent)) error {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return fmt.Errorf("netlink socket: %w", err)
	}
	defer syscall.Close(fd)
	sa := &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK,
		Groups: rtmgrpLink | rtmgrpIPv4Route | rtmgrpIPv6Route}
	if err := syscall.Bind(fd, sa); err != nil {
		return fmt.Errorf("netlink bind: %w", err)
	}
	// Wake the blocking read once a second to notice cancellation.
	tv := syscall.Timeval{Sec: 1}
	syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv)

	// ifindex -> running, seeded now so the first change is reported too.
	oper := map[int32]bool{}
	if ifs, err := net.Interfaces(); err == nil {
		for _, i := range ifs {
			oper[int32(i.Index)] = i.Flags&net.FlagUp != 0 && i.Flags&net.FlagRunning != 0
		}
	}
	buf := make([]byte, 1<<16)
	for ctx.Err() == nil {
		n, _, err := syscall.Recvfrom(fd, buf, 0)
		if err != nil {
			if err == syscall.EAGAIN || err == syscall.EINTR {
				continue
			}
			return fmt.Errorf("netlink read: %w", err)
		}
		now := time.Now()
		msgs, err := syscall.ParseNetlinkMessage(buf[:n])
		if err != nil {
			continue
		}
		for _, m := range msgs {
			switch m.Header.Type {
			case syscall.RTM_NEWROUTE, syscall.RTM_DELROUTE:
				if ev, ok := parseRoute(m, now); ok {
					emit(ev)
				}
			case syscall.RTM_NEWLINK:
				if len(m.Data) < syscall.SizeofIfInfomsg {
					continue
				}
				info := (*syscall.IfInfomsg)(unsafe.Pointer(&m.Data[0]))
				running := info.Flags&syscall.IFF_RUNNING != 0 && info.Flags&syscall.IFF_UP != 0
				prev, seen := oper[info.Index]
				oper[info.Index] = running
				if !seen || prev == running {
					continue // new interface or no state change
				}
				name := ""
				if attrs, err := syscall.ParseNetlinkRouteAttr(&m); err == nil {
					for _, a := range attrs {
						if a.Attr.Type == syscall.IFLA_IFNAME {
							name = string(a.Value[:len(a.Value)-1])
						}
					}
				}
				kind := "link-down"
				if running {
					kind = "link-up"
				}
				emit(KernelEvent{Time: now, Kind: kind, Interface: name})
			}
		}
	}
	return nil
}

func parseRoute(m syscall.NetlinkMessage, now time.Time) (KernelEvent, bool) {
	if len(m.Data) < syscall.SizeofRtMsg {
		return KernelEvent{}, false
	}
	rt := (*syscall.RtMsg)(unsafe.Pointer(&m.Data[0]))
	if rt.Table != syscall.RT_TABLE_MAIN || rt.Type != syscall.RTN_UNICAST {
		return KernelEvent{}, false
	}
	ev := KernelEvent{Time: now, Kind: "route-add"}
	if m.Header.Type == syscall.RTM_DELROUTE {
		ev.Kind = "route-del"
	}
	attrs, err := syscall.ParseNetlinkRouteAttr(&m)
	if err != nil {
		return KernelEvent{}, false
	}
	var dst net.IP
	for _, a := range attrs {
		switch a.Attr.Type {
		case syscall.RTA_DST:
			dst = net.IP(a.Value)
		case syscall.RTA_OIF:
			if len(a.Value) >= 4 {
				if ifc, err := net.InterfaceByIndex(int(binary.NativeEndian.Uint32(a.Value))); err == nil {
					ev.Interface = ifc.Name
				}
			}
		}
	}
	if dst == nil {
		if rt.Family == syscall.AF_INET6 {
			dst = net.IPv6zero
		} else {
			dst = net.IPv4zero
		}
	}
	ev.Prefix = fmt.Sprintf("%s/%d", dst, rt.Dst_len)
	return ev, true
}
