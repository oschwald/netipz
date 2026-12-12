package netipz_test

import (
	"fmt"
	"net/netip"

	"github.com/oschwald/netipz"
)

func ExampleIPSetBuilder() {
	var b netipz.IPSetBuilder
	b.AddPrefix(netip.MustParsePrefix("10.0.0.0/8"))
	b.RemovePrefix(netip.MustParsePrefix("10.1.0.0/16"))
	b.AddRange(netipz.MustParseIPRange("2001:db8::1-2001:db8::ff"))
	set, err := b.IPSet()
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(set.Contains(netip.MustParseAddr("10.2.3.4")))
	fmt.Println(set.Contains(netip.MustParseAddr("10.1.2.3")))
	fmt.Println(set.ContainsPrefix(netip.MustParsePrefix("10.200.0.0/16")))
	// Output:
	// true
	// false
	// true
}

func ExampleIPSet_Prefixes() {
	var b netipz.IPSetBuilder
	b.AddRange(netipz.MustParseIPRange("192.0.2.0-192.0.2.130"))
	set, err := b.IPSet()
	if err != nil {
		fmt.Println(err)
		return
	}

	for _, p := range set.Prefixes() {
		fmt.Println(p)
	}
	// Output:
	// 192.0.2.0/25
	// 192.0.2.128/31
	// 192.0.2.130/32
}

// A builder starts from a set with AddSet. Intersect, RemoveSet and
// Complement then change it.
func ExampleIPSetBuilder_Intersect() {
	setOf := func(prefixes ...string) *netipz.IPSet {
		var b netipz.IPSetBuilder
		for _, p := range prefixes {
			b.AddPrefix(netip.MustParsePrefix(p))
		}
		set, err := b.IPSet()
		if err != nil {
			panic(err)
		}
		return set
	}
	office := setOf("10.0.0.0/8", "192.168.0.0/16")
	blocked := setOf("10.9.0.0/16", "172.16.0.0/12")

	var b netipz.IPSetBuilder
	b.AddSet(office)
	b.Intersect(blocked)
	both, err := b.IPSet()
	if err != nil {
		fmt.Println(err)
		return
	}

	fmt.Println(both.Ranges())
	fmt.Println(office.Overlaps(blocked))
	// Output:
	// [10.9.0.0-10.9.255.255]
	// true
}
