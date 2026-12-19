package main

import (
	"errors"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Check the actual kernel namespace and FDs; neither an environmental flag
// nor a missing PID 1 link is accepted as evidence on its own.
func isolatedReviewNetwork() bool {
	if !reviewInterfacesIsolated() {
		return false
	}
	routes, err := os.ReadFile("/proc/net/route")
	if err != nil || !noIPv4Route(string(routes)) {
		return false
	}
	ipv6, err := os.ReadFile("/proc/net/ipv6_route")
	if err != nil && !os.IsNotExist(err) || !onlyLocalIPv6(string(ipv6)) {
		return false
	}
	fds, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return false
	}
	for _, fd := range fds {
		target, err := os.Readlink(filepath.Join("/proc/self/fd", fd.Name()))
		if os.IsNotExist(err) {
			continue // an own fd opened by the directory read may already be closed
		}
		if err != nil || strings.HasPrefix(target, "socket:") {
			return false
		}
	}
	self, err := os.Readlink("/proc/self/ns/net")
	if err != nil || self == "" {
		return false
	}
	init, err := os.Readlink("/proc/1/ns/net")
	if err == nil {
		return init != "" && init != self
	}
	if !os.IsPermission(err) {
		return false
	}
	// An unprivileged process in a freshly mapped root user namespace
	// cannot inspect the parent's PID1 link. Verify from nsfs instead that
	// this network namespace was created in the current restricted userns.
	return reviewNetworkOwnedBySelfUserNS()
}

func reviewInterfacesIsolated() bool {
	devs, err := net.Interfaces()
	if err != nil {
		// Some stricter hosts disable socket(AF_NETLINK), even for an
		// owned private namespace. Require its nsfs identity independently
		// before using the kernel's per-process procfs projections.
		if !errors.Is(err, syscall.EACCES) && !errors.Is(err, syscall.EPERM) || !reviewNetworkOwnedBySelfUserNS() {
			return false
		}
		device, e1 := os.ReadFile("/proc/self/net/dev")
		fib, e2 := os.ReadFile("/proc/self/net/fib_trie")
		ip6, e3 := os.ReadFile("/proc/self/net/if_inet6")
		return e1 == nil && e2 == nil && (e3 == nil || os.IsNotExist(e3)) && freshProcNetwork(string(device), string(fib), string(ip6))
	}
	if len(devs) != 1 || devs[0].Flags&net.FlagLoopback == 0 {
		return false
	}
	addresses, err := devs[0].Addrs()
	if err != nil {
		return false
	}
	for _, addr := range addresses {
		ip, _, err := net.ParseCIDR(addr.String())
		if err != nil || !ip.IsLoopback() {
			return false
		}
	}
	return true
}

func freshProcNetwork(dev, fib, ip6 string) bool {
	lines := strings.Split(strings.TrimSpace(dev), "\n")
	if len(lines) != 3 || !strings.HasPrefix(strings.TrimSpace(lines[0]), "Inter-|") || !strings.HasPrefix(strings.TrimSpace(lines[1]), "face") {
		return false
	}
	name, info, ok := strings.Cut(lines[2], ":")
	if !ok || strings.TrimSpace(name) != "lo" || len(strings.Fields(info)) != 16 {
		return false
	}
	if !onlyLoopbackIPv4FIB(fib) {
		return false
	}
	for _, line := range strings.Split(ip6, "\n") {
		f := strings.Fields(line)
		if len(f) != 0 && (len(f) != 6 || f[0] != "00000000000000000000000000000001" || f[2] != "80" || f[5] != "lo") {
			return false
		}
	}
	return true
}

// The loopback-only browser renderer may activate its own lo device. Accept
// only kernel trie entries wholly inside 127/8; /proc/net/route still must
// name no forwarding route. This parses no delegated or external network.
func onlyLoopbackIPv4FIB(fib string) bool {
	if strings.TrimSpace(fib) == "" {
		return true
	}
	section, afterLeaf := 0, false
	for _, row := range strings.Split(fib, "\n") {
		f := strings.Fields(row)
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "Main:", "Local:":
			if len(f) != 1 || section == 0 && f[0] != "Main:" || section == 1 && f[0] != "Local:" || section >= 2 {
				return false
			}
			section++
			afterLeaf = false
		case "+--":
			if section == 0 || len(f) != 5 {
				return false
			}
			p, err := netip.ParsePrefix(f[1])
			if err != nil || !p.Addr().Is4() || !p.Addr().IsLoopback() || p.Bits() < 8 || p.Masked() != p {
				return false
			}
			for _, count := range f[2:] {
				if _, err := strconv.ParseUint(count, 10, 32); err != nil {
					return false
				}
			}
			afterLeaf = false
		case "|--":
			if section == 0 || len(f) != 2 {
				return false
			}
			ip, err := netip.ParseAddr(f[1])
			if err != nil || !ip.Is4() || !ip.IsLoopback() {
				return false
			}
			afterLeaf = true
		default:
			if !afterLeaf || len(f) != 3 || !strings.HasPrefix(f[0], "/") ||
				!(f[1] == "host" && f[2] == "LOCAL" || f[1] == "link" && f[2] == "BROADCAST") {
				return false
			}
			mask, err := strconv.ParseUint(f[0][1:], 10, 8)
			if err != nil || mask < 8 || mask > 32 {
				return false
			}
		}
	}
	return section == 2
}

func reviewNetworkOwnedBySelfUserNS() bool {
	for _, mapping := range []string{"uid_map", "gid_map"} {
		raw, err := os.ReadFile("/proc/self/" + mapping)
		if err != nil || !singleMappedRoot(string(raw)) {
			return false
		}
	}
	f, err := os.Open("/proc/self/ns/net")
	if err != nil {
		return false
	}
	defer f.Close()
	// Linux uapi/linux/nsfs.h: NS_GET_USERNS = _IO(0xb7, 0x1).
	fd, _, sysErr := syscall.Syscall(syscall.SYS_IOCTL, f.Fd(), 0xb701, 0)
	if sysErr != 0 {
		return false
	}
	syscall.CloseOnExec(int(fd))
	owner := os.NewFile(fd, "netns-owner")
	defer owner.Close()
	info, e1 := owner.Stat()
	ours, e2 := os.Stat("/proc/self/ns/user")
	return e1 == nil && e2 == nil && os.SameFile(info, ours)
}

func noIPv4Route(raw string) bool {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return true
	}
	f := strings.Fields(raw)
	return len(f) == 11 && f[0] == "Iface" && f[1] == "Destination" && f[2] == "Gateway"
}

func onlyLocalIPv6(raw string) bool {
	const zero = "00000000000000000000000000000000"
	for _, line := range strings.Split(raw, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 {
			continue
		}
		if len(f) != 10 || f[9] != "lo" || f[2] != zero || f[3] != "00" || f[4] != zero {
			return false
		}
		if f[0] == "00000000000000000000000000000001" && f[1] == "80" {
			continue
		}
		flags, err := strconv.ParseUint(f[8], 16, 32)
		if err != nil || f[0] != zero || f[1] != "00" || flags&0x0200 == 0 {
			return false // the default route must be the kernel's explicit reject
		}
	}
	return true
}

func singleMappedRoot(raw string) bool {
	m := strings.Fields(raw)
	return len(m) == 3 && m[0] == "0" && m[2] == "1"
}
