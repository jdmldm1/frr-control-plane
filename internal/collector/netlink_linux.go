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

const (
	// Values from linux/rtnetlink.h (not exported by package syscall).
	rtmgrpLink      = 0x1
	rtmgrpIPv4Route = 0x40
	rtmgrpIPv6Route = 0x400
)

func WatchKernel(ctx context.Context, emit func(KernelEvent)) error {
	fd, err := syscall.Socket(syscall.AF_NETLINK, syscall.SOCK_RAW|syscall.SOCK_CLOEXEC, syscall.NETLINK_ROUTE)
	if err != nil {
		return fmt.Errorf("netlink socket: %w", err)
	}
	defer func() { _ = syscall.Close(fd) }()
	sa := &syscall.SockaddrNetlink{Family: syscall.AF_NETLINK,
		Groups: rtmgrpLink | rtmgrpIPv4Route | rtmgrpIPv6Route}
	if err := syscall.Bind(fd, sa); err != nil {
		return fmt.Errorf("netlink bind: %w", err)
	}

	tv := syscall.Timeval{Sec: 1}
	_ = syscall.SetsockoptTimeval(fd, syscall.SOL_SOCKET, syscall.SO_RCVTIMEO, &tv)

	oper := map[int32]bool{}
	if ifs, err := net.Interfaces(); err == nil {
		for _, i := range ifs {
			oper[int32(i.Index)] = i.Flags&net.FlagUp != 0 && i.Flags&net.FlagRunning != 0 // #nosec G115 -- kernel interface indexes fit in int32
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
				info := (*syscall.IfInfomsg)(unsafe.Pointer(&m.Data[0])) // #nosec G103 -- netlink message header cast, length checked above
				running := info.Flags&syscall.IFF_RUNNING != 0 && info.Flags&syscall.IFF_UP != 0
				prev, seen := oper[info.Index]
				oper[info.Index] = running
				if !seen || prev == running {
					continue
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
	rt := (*syscall.RtMsg)(unsafe.Pointer(&m.Data[0])) // #nosec G103 -- netlink message header cast, length checked above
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
