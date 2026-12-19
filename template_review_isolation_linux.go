package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Check the actual kernel namespace and FDs; neither an environmental flag
// nor a missing PID 1 link is accepted as evidence on its own.
func isolatedReviewNetwork() bool {
	devs, err := net.Interfaces()
	if err != nil || len(devs) != 1 || devs[0].Flags&net.FlagLoopback == 0 {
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
	routes, err := os.ReadFile("/proc/net/route")
	if err != nil || len(strings.Split(strings.TrimSpace(string(routes)), "\n")) != 1 {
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
