package netipz

import (
	"net"
	"net/netip"
	"slices"
	"testing"
)

func TestIPRangeFrom(t *testing.T) {
	r := IPRangeFrom(addr("fe80::1%eth0"), addr("fe80::9%eth1"))
	if r.From() != addr("fe80::1") || r.To() != addr("fe80::9") {
		t.Errorf("got %v-%v, want the addresses with no zone", r.From(), r.To())
	}
}

func TestIPRangeValidity(t *testing.T) {
	tests := []struct {
		r           IPRange
		valid, zero bool
		str         string
	}{
		{IPRangeFrom(addr("10.0.0.1"), addr("10.0.0.5")), true, false, "10.0.0.1-10.0.0.5"},
		{IPRangeFrom(addr("10.0.0.1"), addr("10.0.0.1")), true, false, "10.0.0.1-10.0.0.1"},
		{IPRangeFrom(addr("::1"), addr("::ffff")), true, false, "::1-::ffff"},
		{IPRangeFrom(addr("10.0.0.5"), addr("10.0.0.1")), false, false, "invalid IPRange"},
		{IPRangeFrom(addr("10.0.0.1"), addr("::1")), false, false, "invalid IPRange"},
		{IPRangeFrom(addr("::ffff:10.0.0.1"), addr("10.0.0.9")), false, false, "invalid IPRange"},
		{IPRangeFrom(addr("10.0.0.1"), netip.Addr{}), false, false, "zero IPRange"},
		{IPRangeFrom(netip.Addr{}, addr("10.0.0.1")), false, false, "zero IPRange"},
		{IPRange{}, false, true, "zero IPRange"},
	}
	for _, tt := range tests {
		if got := tt.r.IsValid(); got != tt.valid {
			t.Errorf("%v-%v: IsValid = %v", tt.r.From(), tt.r.To(), got)
		}
		if got := tt.r.Valid(); got != tt.valid {
			t.Errorf("%v-%v: Valid = %v", tt.r.From(), tt.r.To(), got)
		}
		if got := tt.r.IsZero(); got != tt.zero {
			t.Errorf("%v-%v: IsZero = %v", tt.r.From(), tt.r.To(), got)
		}
		if got := tt.r.String(); got != tt.str {
			t.Errorf("%v-%v: String = %q, want %q", tt.r.From(), tt.r.To(), got, tt.str)
		}
	}
}

func TestParseIPRange(t *testing.T) {
	r, err := ParseIPRange("10.0.0.1-10.0.0.5")
	if err != nil || r != IPRangeFrom(addr("10.0.0.1"), addr("10.0.0.5")) {
		t.Errorf("got %v, %v", r, err)
	}
	r, err = ParseIPRange("fe80::1%eth0-fe80::2%eth0")
	if err != nil || r != IPRangeFrom(addr("fe80::1"), addr("fe80::2")) {
		t.Errorf("a range with zones: got %v, %v", r, err)
	}
	for _, s := range []string{"", "10.0.0.1", "10.0.0.1-", "-10.0.0.1", "x-10.0.0.1", "10.0.0.1-x", "10.0.0.5-10.0.0.1", "10.0.0.1-::1", "10.0.0.1-10.0.0.2-10.0.0.3"} {
		if r, err := ParseIPRange(s); err == nil {
			t.Errorf("ParseIPRange(%q) = %v with no error", s, r)
		}
	}
	if got := MustParseIPRange("::1-::2"); got != IPRangeFrom(addr("::1"), addr("::2")) {
		t.Errorf("MustParseIPRange = %v", got)
	}
	defer func() {
		if recover() == nil {
			t.Error("MustParseIPRange of a bad string must panic")
		}
	}()
	MustParseIPRange("bad")
}

func TestIPRangeText(t *testing.T) {
	r := rng("10.0.0.1-10.0.0.5")
	text, err := r.MarshalText()
	if err != nil || string(text) != "10.0.0.1-10.0.0.5" {
		t.Errorf("MarshalText = %q, %v", text, err)
	}
	if got := string(r.AppendTo([]byte("x="))); got != "x=10.0.0.1-10.0.0.5" {
		t.Errorf("AppendTo = %q", got)
	}
	var back IPRange
	if err := back.UnmarshalText(text); err != nil || back != r {
		t.Errorf("UnmarshalText = %v, %v", back, err)
	}
	if err := back.UnmarshalText(text); err == nil {
		t.Error("UnmarshalText into a range that is not zero must fail")
	}

	text, err = IPRange{}.MarshalText()
	if err != nil || text == nil || len(text) != 0 {
		t.Errorf("MarshalText of the zero range = %#v, %v", text, err)
	}
	if got := (IPRange{}).AppendTo([]byte("x")); string(got) != "x" {
		t.Errorf("AppendTo of the zero range = %q", got)
	}
	var empty IPRange
	if err := empty.UnmarshalText(nil); err != nil || !empty.IsZero() {
		t.Errorf("UnmarshalText of no text = %v, %v", empty, err)
	}
	if err := empty.UnmarshalText([]byte("bad")); err == nil {
		t.Error("UnmarshalText of bad text must fail")
	}
}

func TestIPRangeContainsAndOverlaps(t *testing.T) {
	r := rng("10.0.0.5-10.0.0.9")
	for ip, want := range map[string]bool{
		"10.0.0.4": false, "10.0.0.5": true, "10.0.0.9": true, "10.0.0.10": false,
		"::ffff:10.0.0.6": false, "::1": false,
	} {
		if got := r.Contains(addr(ip)); got != want {
			t.Errorf("Contains(%s) = %v", ip, got)
		}
	}
	r6 := rng("fe80::1-fe80::9")
	if r6.Contains(addr("fe80::2%eth0")) || !r6.Contains(addr("fe80::2")) {
		t.Error("Contains must be false for an address with a zone and true without it")
	}
	if r.Contains(netip.Addr{}) || (IPRange{}).Contains(addr("10.0.0.5")) {
		t.Error("Contains must be false for the zero address and for the zero range")
	}
	reversed := IPRangeFrom(addr("10.0.0.9"), addr("10.0.0.5"))
	if reversed.Contains(addr("10.0.0.6")) {
		t.Error("a range that is not valid contains nothing")
	}

	for s, want := range map[string]bool{
		"10.0.0.1-10.0.0.4": false, "10.0.0.1-10.0.0.5": true, "10.0.0.6-10.0.0.7": true,
		"10.0.0.9-10.0.0.20": true, "10.0.0.10-10.0.0.20": false, "::1-::2": false,
	} {
		o := rng(s)
		if r.Overlaps(o) != want || o.Overlaps(r) != want {
			t.Errorf("Overlaps(%s) = %v", s, !want)
		}
	}
	if r.Overlaps(reversed) || reversed.Overlaps(r) || r.Overlaps(IPRange{}) {
		t.Error("a range that is not valid overlaps nothing")
	}
}

func TestIPRangePrefixes(t *testing.T) {
	tests := []struct {
		r    string
		want []string
	}{
		{"10.0.0.0-10.0.0.255", []string{"10.0.0.0/24"}},
		{"10.0.0.1-10.0.0.1", []string{"10.0.0.1/32"}},
		{"10.0.0.1-10.0.0.6", []string{"10.0.0.1/32", "10.0.0.2/31", "10.0.0.4/31", "10.0.0.6/32"}},
		{"0.0.0.0-255.255.255.255", []string{"0.0.0.0/0"}},
		{"0.0.0.1-255.255.255.255", []string{
			"0.0.0.1/32", "0.0.0.2/31", "0.0.0.4/30", "0.0.0.8/29", "0.0.0.16/28", "0.0.0.32/27",
			"0.0.0.64/26", "0.0.0.128/25", "0.0.1.0/24", "0.0.2.0/23", "0.0.4.0/22", "0.0.8.0/21",
			"0.0.16.0/20", "0.0.32.0/19", "0.0.64.0/18", "0.0.128.0/17", "0.1.0.0/16", "0.2.0.0/15",
			"0.4.0.0/14", "0.8.0.0/13", "0.16.0.0/12", "0.32.0.0/11", "0.64.0.0/10", "0.128.0.0/9",
			"1.0.0.0/8", "2.0.0.0/7", "4.0.0.0/6", "8.0.0.0/5", "16.0.0.0/4", "32.0.0.0/3",
			"64.0.0.0/2", "128.0.0.0/1",
		}},
		{"255.255.255.254-255.255.255.255", []string{"255.255.255.254/31"}},
		{"::-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", []string{"::/0"}},
		{"fd00::-fd00::ffff:ffff:ffff:ffff", []string{"fd00::/64"}},
		{
			"fd00::ffff:ffff:ffff:ffff-fd00:0:0:1::",
			[]string{"fd00::ffff:ffff:ffff:ffff/128", "fd00:0:0:1::/128"},
		},
		{"::ffff:10.0.0.0-::ffff:10.0.0.255", []string{"::ffff:10.0.0.0/120"}},
	}
	for _, tt := range tests {
		got := []string{}
		for _, p := range rng(tt.r).Prefixes() {
			got = append(got, p.String())
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("Prefixes(%s) = %v, want %v", tt.r, got, tt.want)
		}
		p, ok := rng(tt.r).Prefix()
		if ok != (len(tt.want) == 1) || ok && p.String() != tt.want[0] {
			t.Errorf("Prefix(%s) = %v, %v", tt.r, p, ok)
		}
	}

	reversed := IPRangeFrom(addr("10.0.0.9"), addr("10.0.0.5"))
	if got := reversed.Prefixes(); got != nil {
		t.Errorf("Prefixes of a range that is not valid = %v", got)
	}
	// netipx drops dst for a range that is not valid.
	if got := reversed.AppendPrefixes([]netip.Prefix{pfx("1.0.0.0/8")}); got != nil {
		t.Errorf("AppendPrefixes of a range that is not valid = %v", got)
	}
	if _, ok := reversed.Prefix(); ok {
		t.Error("Prefix of a range that is not valid must not be ok")
	}
	got := rng("10.0.0.0-10.0.0.1").AppendPrefixes([]netip.Prefix{pfx("1.0.0.0/8")})
	if want := []netip.Prefix{pfx("1.0.0.0/8"), pfx("10.0.0.0/31")}; !slices.Equal(got, want) {
		t.Errorf("AppendPrefixes = %v, want %v", got, want)
	}
}

func TestRangeOfPrefix(t *testing.T) {
	for p, want := range map[string]string{
		"10.1.2.3/20":      "10.1.0.0-10.1.15.255",
		"10.1.2.3/32":      "10.1.2.3-10.1.2.3",
		"0.0.0.0/0":        "0.0.0.0-255.255.255.255",
		"fd00::1/64":       "fd00::-fd00::ffff:ffff:ffff:ffff",
		"fd00::1/65":       "fd00::-fd00::7fff:ffff:ffff:ffff",
		"fd00:1::/16":      "fd00::-fd00:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
		"fd00::1/128":      "fd00::1-fd00::1",
		"::/0":             "::-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
		"::ffff:a00:0/104": "::ffff:10.0.0.0-::ffff:10.255.255.255",
	} {
		if got := RangeOfPrefix(pfx(p)); got != rng(want) {
			t.Errorf("RangeOfPrefix(%s) = %v, want %s", p, got, want)
		}
	}
	if got := RangeOfPrefix(netip.Prefix{}); !got.IsZero() {
		t.Errorf("RangeOfPrefix of the zero prefix = %v", got)
	}
	if got := RangeOfPrefix(netip.PrefixFrom(addr("10.0.0.1"), 33)); !got.IsZero() {
		t.Errorf("RangeOfPrefix of a prefix that is not valid = %v", got)
	}
}

func TestPrefixLastIP(t *testing.T) {
	// PrefixLastIP does not mask the address first.
	for p, want := range map[string]string{
		"10.1.2.3/20": "10.1.15.255", "10.1.2.3/32": "10.1.2.3", "10.1.2.3/0": "255.255.255.255",
		"fd00::1/64": "fd00::ffff:ffff:ffff:ffff", "fd00::1/128": "fd00::1", "fd00::1/127": "fd00::1",
		"fd00::/1": "ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff",
	} {
		if got := PrefixLastIP(pfx(p)); got != addr(want) {
			t.Errorf("PrefixLastIP(%s) = %v, want %s", p, got, want)
		}
	}
	if got := PrefixLastIP(netip.Prefix{}); got.IsValid() {
		t.Errorf("PrefixLastIP of the zero prefix = %v", got)
	}
}

func TestAddrNextAndPrior(t *testing.T) {
	tests := []struct{ ip, next, prior string }{
		{"10.0.0.1", "10.0.0.2", "10.0.0.0"},
		{"10.0.0.255", "10.0.1.0", "10.0.0.254"},
		{"0.0.0.0", "0.0.0.1", ""},
		{"255.255.255.255", "", "255.255.255.254"},
		{"::", "::1", ""},
		{"::ffff:ffff:ffff:ffff", "0:0:0:1::", "::ffff:ffff:ffff:fffe"},
		{"ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff", "", "ffff:ffff:ffff:ffff:ffff:ffff:ffff:fffe"},
		{"fe80::1%eth0", "fe80::2%eth0", "fe80::%eth0"},
	}
	parse := func(s string) netip.Addr {
		if s == "" {
			return netip.Addr{}
		}
		return addr(s)
	}
	for _, tt := range tests {
		if got := AddrNext(addr(tt.ip)); got != parse(tt.next) {
			t.Errorf("AddrNext(%s) = %v, want %q", tt.ip, got, tt.next)
		}
		if got := AddrPrior(addr(tt.ip)); got != parse(tt.prior) {
			t.Errorf("AddrPrior(%s) = %v, want %q", tt.ip, got, tt.prior)
		}
	}
	// netipx returns ::1 for the address after the zero Addr.
	if got := AddrNext(netip.Addr{}); got != addr("::1") {
		t.Errorf("AddrNext of the zero Addr = %v", got)
	}
	if got := AddrPrior(netip.Addr{}); got.IsValid() {
		t.Errorf("AddrPrior of the zero Addr = %v", got)
	}
}

func TestComparePrefix(t *testing.T) {
	// The order is: address length, then prefix length, then address.
	sorted := []netip.Prefix{
		pfx("10.0.0.0/8"), pfx("11.0.0.0/8"), pfx("10.0.0.0/16"), pfx("10.0.0.0/24"),
		pfx("::/0"), pfx("fd00::/8"), pfx("::/64"),
	}
	for i, a := range sorted {
		for j, b := range sorted {
			want := 0
			if i < j {
				want = -1
			} else if i > j {
				want = 1
			}
			if got := ComparePrefix(a, b); got != want {
				t.Errorf("ComparePrefix(%v, %v) = %d, want %d", a, b, got, want)
			}
		}
	}
}

func TestParsePrefixOrAddr(t *testing.T) {
	for s, want := range map[string]string{
		"192.0.2.1": "192.0.2.1", "192.0.2.1/24": "192.0.2.1", "2001:db8::68": "2001:db8::68",
		"2001:db8::68/96": "2001:db8::68", "fe80::1%eth0": "fe80::1%eth0",
	} {
		if got, err := ParsePrefixOrAddr(s); err != nil || got != addr(want) {
			t.Errorf("ParsePrefixOrAddr(%q) = %v, %v", s, got, err)
		}
	}
	for _, s := range []string{"", "x", "192.0.2.1/33", "192.0.2.1/", "/24"} {
		if _, err := ParsePrefixOrAddr(s); err == nil {
			t.Errorf("ParsePrefixOrAddr(%q) must fail", s)
		}
	}
}

func TestFromStdIP(t *testing.T) {
	v4 := net.ParseIP("10.0.0.1") // 16 bytes, IPv4-mapped
	if got, ok := FromStdIP(v4); !ok || got != addr("10.0.0.1") {
		t.Errorf("FromStdIP = %v, %v", got, ok)
	}
	if got, ok := FromStdIPRaw(v4); !ok || got != addr("::ffff:10.0.0.1") {
		t.Errorf("FromStdIPRaw = %v, %v", got, ok)
	}
	if got := MustFromStdIP(net.ParseIP("fd00::1")); got != addr("fd00::1") {
		t.Errorf("MustFromStdIP = %v", got)
	}
	if _, ok := FromStdIP(net.IP{1, 2, 3}); ok {
		t.Error("FromStdIP of 3 bytes must not be ok")
	}
	if _, ok := FromStdIPRaw(nil); ok {
		t.Error("FromStdIPRaw of nil must not be ok")
	}
	defer func() {
		if recover() == nil {
			t.Error("MustFromStdIP of 3 bytes must panic")
		}
	}()
	MustFromStdIP(net.IP{1, 2, 3})
}

func TestFromStdAddr(t *testing.T) {
	got, ok := FromStdAddr(net.ParseIP("10.0.0.1"), 80, "")
	if !ok || got != netip.MustParseAddrPort("10.0.0.1:80") {
		t.Errorf("got %v, %v", got, ok)
	}
	got, ok = FromStdAddr(net.ParseIP("fe80::1"), 65535, "eth0")
	if !ok || got != netip.MustParseAddrPort("[fe80::1%eth0]:65535") {
		t.Errorf("got %v, %v", got, ok)
	}
	bad := []struct {
		ip   net.IP
		port int
		zone string
	}{
		{net.IP{1, 2, 3}, 80, ""},
		{net.ParseIP("10.0.0.1"), -1, ""},
		{net.ParseIP("10.0.0.1"), 65536, ""},
		{net.ParseIP("10.0.0.1"), 80, "eth0"},
	}
	for _, tt := range bad {
		if got, ok := FromStdAddr(tt.ip, tt.port, tt.zone); ok || got.IsValid() {
			t.Errorf("FromStdAddr(%v, %d, %q) = %v, %v", tt.ip, tt.port, tt.zone, got, ok)
		}
	}
}

// The mask of a net.IPNet can have a length that differs from the length
// of its address.
func TestFromStdIPNetMaskOfOtherLength(t *testing.T) {
	v4, v4In6 := net.IP{10, 0, 0, 0}, net.ParseIP("10.0.0.0")
	tests := []struct {
		ip   net.IP
		mask net.IPMask
		want string // empty if the result must not be ok
	}{
		{v4In6, net.CIDRMask(24, 32), "10.0.0.0/24"},
		{v4In6, net.CIDRMask(104, 128), "10.0.0.0/8"},
		{v4In6, net.CIDRMask(96, 128), "10.0.0.0/0"},
		{v4In6, net.CIDRMask(128, 128), "10.0.0.0/32"},
		{v4In6, net.CIDRMask(95, 128), ""},
		{v4In6, net.CIDRMask(24, 128), ""},
		{v4In6, net.CIDRMask(0, 128), ""},
		{v4, net.CIDRMask(104, 128), "10.0.0.0/8"},
		{v4, net.CIDRMask(24, 128), ""},
		{net.ParseIP("2001:db8::"), net.CIDRMask(24, 32), ""},
		{net.ParseIP("2001:db8::"), net.CIDRMask(24, 128), "2001:db8::/24"},
	}
	for _, tt := range tests {
		var want netip.Prefix
		if tt.want != "" {
			want = pfx(tt.want)
		}
		got, ok := FromStdIPNet(&net.IPNet{IP: tt.ip, Mask: tt.mask})
		if got != want || ok != (tt.want != "") {
			t.Errorf(
				"FromStdIPNet of %d bytes %v with mask %v = %v, %v, want %q",
				len(tt.ip), tt.ip, tt.mask, got, ok, tt.want,
			)
		}
	}
}

func TestStdIPNet(t *testing.T) {
	_, n, err := net.ParseCIDR("10.1.2.3/20")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := FromStdIPNet(n); !ok || got != pfx("10.1.0.0/20") {
		t.Errorf("FromStdIPNet = %v, %v", got, ok)
	}
	_, n6, err := net.ParseCIDR("fd00::/8")
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := FromStdIPNet(n6); !ok || got != pfx("fd00::/8") {
		t.Errorf("FromStdIPNet = %v, %v", got, ok)
	}
	holes := net.IPMask(net.ParseIP("ffff:ffff:ffff:ffff:ffff:ffff:ff00:ff00"))
	for _, bad := range []*net.IPNet{
		{IP: net.IP{1, 2, 3}, Mask: net.CIDRMask(8, 32)},
		{IP: net.IP{1, 2, 3}, Mask: net.CIDRMask(128, 128)},
		{IP: net.ParseIP("10.0.0.0"), Mask: net.IPMask{255, 255}},
		{IP: net.ParseIP("10.0.0.0"), Mask: net.IPMask{255, 0, 255, 0}},
		{IP: net.ParseIP("10.0.0.0"), Mask: holes},
		{IP: net.ParseIP("fd00::"), Mask: holes},
	} {
		if got, ok := FromStdIPNet(bad); ok {
			t.Errorf("FromStdIPNet(%v) = %v, want not ok", bad, got)
		}
	}

	got := PrefixIPNet(pfx("10.1.2.3/20"))
	if got.String() != "10.1.2.3/20" || len(got.IP) != 4 {
		t.Errorf("PrefixIPNet = %v", got)
	}
	if got := PrefixIPNet(netip.Prefix{}); got == nil || got.IP != nil || got.Mask != nil {
		t.Errorf("PrefixIPNet of the zero prefix = %#v", got)
	}
	got = AddrIPNet(addr("fd00::1%eth0"))
	if got.String() != "fd00::1/128" {
		t.Errorf("AddrIPNet = %v", got)
	}
	if got := AddrIPNet(addr("10.0.0.1")); got.String() != "10.0.0.1/32" {
		t.Errorf("AddrIPNet = %v", got)
	}
	if got := AddrIPNet(netip.Addr{}); got == nil || got.IP != nil {
		t.Errorf("AddrIPNet of the zero Addr = %#v", got)
	}
}
