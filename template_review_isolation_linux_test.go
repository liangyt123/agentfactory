package main

import (
	"strings"
	"testing"
)

func TestReviewIsolationDoesNotAcceptGlobalMappingOrHiddenRoute(t *testing.T) {
	if !singleMappedRoot("0 1000 1\n") || singleMappedRoot("0 0 4294967295\n") || singleMappedRoot("0 1000 1\n1 1001 1") {
		t.Fatal("mapped root must be individual, not the host namespace")
	}
	const zero = "00000000000000000000000000000000"
	const loop = "00000000000000000000000000000001"
	reject := zero + " 00 " + zero + " 00 " + zero + " ffffffff 00000000 00000000 00200200 lo"
	local := loop + " 80 " + zero + " 00 " + zero + " 00000000 00000000 00000000 80200001 lo"
	out := zero + " 00 " + zero + " 00 " + loop + " ffffffff 00000000 00000000 00000003 eth0"
	if !onlyLocalIPv6(reject+"\n"+local) || onlyLocalIPv6(out) || onlyLocalIPv6(zero+" 00 "+zero+" 00 "+zero+" 00000001 00000000 00000000 00000001 lo") {
		t.Fatal("IPv6 proof accepted a real default route or rejected loopback")
	}
}

func TestRestrictedProcNetworkNeedsFreshSingleLoopbackNamespace(t *testing.T) {
	dev := "Inter-| Receive | Transmit\n face | bytes packets errs drop fifo frame compressed multicast | bytes packets errs drop fifo colls carrier compressed\n lo: 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0\n"
	fib := "Main:\nLocal:\n"
	if !freshProcNetwork(dev, "", "") || !freshProcNetwork(dev, fib, "") || !freshProcNetwork(dev, fib, "00000000000000000000000000000001 01 80 10 80 lo\n") ||
		freshProcNetwork(dev+"eth0: 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0 0\n", fib, "") ||
		freshProcNetwork(dev, fib+"|-- 192.0.2.1\n /32 host LOCAL\n", "") ||
		freshProcNetwork(dev, fib, "20010db8000000000000000000000001 01 40 00 80 lo\n") {
		t.Fatal("restricted procfs evidence must show exactly only an unconfigured loopback namespace")
	}
}

func TestOwnedNamespaceAllowsActiveLoopbackButNoOtherIPv4FIB(t *testing.T) {
	const branch = "  +-- 127.0.0.0/8 2 0 2\n     +-- 127.0.0.0/31 1 0 0\n        |-- 127.0.0.0\n           /8 host LOCAL\n        |-- 127.0.0.1\n           /32 host LOCAL\n     |-- 127.255.255.255\n        /32 link BROADCAST\n"
	good := "Main:\n" + branch + "Local:\n" + branch
	if !onlyLoopbackIPv4FIB(good) {
		t.Fatal("exact fresh kernel loopback trie rejected")
	}
	for _, tc := range []struct{ from, to string }{
		{"127.0.0.0/8", "0.0.0.0/0"},
		{"127.0.0.0/8", "127.0.0.0/7"},
		{"127.0.0.0/8", "127.0.0.1/8"},
		{"127.0.0.1\n", "192.0.2.1\n"},
		{"127.0.0.1\n", "::ffff:127.0.0.1\n"},
		{"/8 host LOCAL", "/0 host LOCAL"},
		{"/8 host LOCAL", "/8 universe UNICAST"},
		{"Local:\n", "Other:\n"},
	} {
		if onlyLoopbackIPv4FIB(strings.Replace(good, tc.from, tc.to, 1)) {
			t.Fatalf("accepted a nonlocal or ambiguous route: %q -> %q", tc.from, tc.to)
		}
	}
}
