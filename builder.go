package netipz

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"

	"github.com/oschwald/netipz/internal/layout"
)

// IPSetBuilder collects addresses, prefixes and ranges and makes an IPSet
// from them.
//
// The zero value is an empty builder that is ready for use. Each method acts
// on the set as it is at the time of the call, so a later Add can put back
// an address that Remove took out. The input can overlap in any way.
//
// The methods do not return errors. The builder skips input that is not
// valid and keeps an error for it. The IPSet method returns those errors.
//
// A builder is not safe for use from many goroutines at the same time.
// Copy a builder with Clone. A copy made by assignment shares memory with
// the original, and a change to one of the two can show in the other.
//
// A set holds at most 2^32-1 boundaries of each address family. A range
// has 2 boundaries, or 1 if it ends at the highest address. The IPSet
// method panics above that. Such a set needs more than 16 GiB.
type IPSetBuilder struct {
	// v4 and v6 are the boundary arrays of the set as it was at the last
	// flush. Nothing writes to an array after it is made, so sets and
	// clones can share one.
	v4 []uint32
	v6 []layout.U128

	// pending4 and pending6 are the ranges that are not in v4 and v6 yet.
	// In each of the two, all ranges are adds or all are removes.
	pending4 []layout.Span[uint32]
	pending6 []layout.Span[layout.U128]

	// invalid holds one error for each input that was not valid.
	invalid []error

	// pendingRemove4 and pendingRemove6 say that the pending ranges of
	// the family are removes.
	pendingRemove4 bool
	pendingRemove6 bool
}

// Clone returns an independent copy of b. A later change to one of the two
// builders does not show in the other. The copy starts with no errors.
//
// Clone only reads b, so many goroutines can clone one builder at the same
// time.
func (b *IPSetBuilder) Clone() *IPSetBuilder {
	return &IPSetBuilder{
		v4: b.v4,
		v6: b.v6,
		// A flush sorts the pending ranges in place, so the copy needs
		// its own.
		pending4:       slices.Clone(b.pending4),
		pending6:       slices.Clone(b.pending6),
		pendingRemove4: b.pendingRemove4,
		pendingRemove6: b.pendingRemove6,
	}
}

// Add puts ip in the set.
func (b *IPSetBuilder) Add(ip netip.Addr) { b.changeAddr(ip, false) }

// AddPrefix puts every address of p in the set. It ignores host bits in p.
func (b *IPSetBuilder) AddPrefix(p netip.Prefix) { b.changePrefix(p, false) }

// AddRange puts every address of r in the set.
func (b *IPSetBuilder) AddRange(r IPRange) { b.changeRange(r, false) }

// AddSet puts every address of set in the builder. A nil set adds nothing.
func (b *IPSetBuilder) AddSet(set *IPSet) {
	if set != nil {
		b.merge(set, layout.Union)
	}
}

// Remove takes ip out of the set.
func (b *IPSetBuilder) Remove(ip netip.Addr) { b.changeAddr(ip, true) }

// RemovePrefix takes every address of p out of the set. It ignores host
// bits in p.
func (b *IPSetBuilder) RemovePrefix(p netip.Prefix) { b.changePrefix(p, true) }

// RemoveRange takes every address of r out of the set.
func (b *IPSetBuilder) RemoveRange(r IPRange) { b.changeRange(r, true) }

// RemoveSet takes every address of set out of the builder. A nil set
// removes nothing.
func (b *IPSetBuilder) RemoveSet(set *IPSet) {
	if set != nil {
		b.merge(set, layout.Subtract)
	}
}

// Complement replaces the set with every IPv4 and IPv6 address that is not
// in it.
func (b *IPSetBuilder) Complement() {
	b.flush()
	b.v4 = layout.Complement4(b.v4)
	b.v6 = layout.Complement6(b.v6)
}

// Intersect keeps only the addresses that are also in set. A nil set
// leaves the builder empty.
func (b *IPSetBuilder) Intersect(set *IPSet) {
	if set == nil {
		// netipx leaves b empty here.
		set = new(IPSet)
	}
	b.merge(set, layout.Intersect)
}

// IPSet returns the set as it is now. The returned set does not change when
// the builder changes later.
//
// The error is not nil if the builder got input that was not valid since
// the last call. The returned set is usable in that case too. It holds the
// result of the valid input. The call clears the errors, and the builder
// stays usable.
func (b *IPSetBuilder) IPSet() (*IPSet, error) {
	b.flush()
	err := errors.Join(b.invalid...)
	b.invalid = nil
	return newIPSet(b.v4, b.v6), err
}

// changeAddr puts ip in the set, or takes it out if remove is true.
func (b *IPSetBuilder) changeAddr(ip netip.Addr, remove bool) {
	if !ip.IsValid() {
		b.invalid = append(
			b.invalid,
			errors.New("netipz: "+opName(remove)+" of an address that is not valid"),
		)
		return
	}
	b.pend(IPRangeFrom(ip, ip), remove)
}

// pend adds r to the pending ranges. r must be valid.
func (b *IPSetBuilder) pend(r IPRange, remove bool) {
	if r.from.Is4() {
		b.pendSpans([]layout.Span[uint32]{span4(r)}, nil, remove)
	} else {
		b.pendSpans(nil, []layout.Span[layout.U128]{span6(r)}, remove)
	}
}

func (b *IPSetBuilder) pendSpans(
	v4 []layout.Span[uint32],
	v6 []layout.Span[layout.U128],
	remove bool,
) {
	// The order of an add and a remove matters, so the pending ranges of
	// the other kind go first. A change in one family cannot affect the
	// other, so each family has its own pending ranges.
	if len(v4) > 0 {
		if remove != b.pendingRemove4 {
			b.flush4()
			b.pendingRemove4 = remove
		}
		b.pending4 = append(b.pending4, v4...)
	}
	if len(v6) > 0 {
		if remove != b.pendingRemove6 {
			b.flush6()
			b.pendingRemove6 = remove
		}
		b.pending6 = append(b.pending6, v6...)
	}
}

// changePrefix is changeAddr for every address of p.
func (b *IPSetBuilder) changePrefix(p netip.Prefix, remove bool) {
	if !p.IsValid() {
		b.invalid = append(b.invalid, fmt.Errorf(
			"netipz: %sPrefix of %v/%d, which is not a valid prefix",
			opName(remove),
			p.Addr(),
			p.Bits(),
		))
		return
	}
	b.pend(RangeOfPrefix(p), remove)
}

// changeRange is changeAddr for every address of r.
func (b *IPSetBuilder) changeRange(r IPRange, remove bool) {
	if !r.IsValid() {
		b.invalid = append(b.invalid, fmt.Errorf(
			"netipz: %sRange of %v to %v, which is not a valid range",
			opName(remove),
			r.From(),
			r.To(),
		))
		return
	}
	b.pend(r, remove)
}

func (b *IPSetBuilder) merge(set *IPSet, op layout.Op) {
	b4, b6 := set.v4.Bounds(), set.v6.Bounds()
	// An empty set changes nothing, so it must not flush the pending
	// ranges of the other kind.
	if op != layout.Intersect && len(b4)+len(b6) == 0 {
		return
	}
	// A merge reads the whole set of the builder. For a set that is much
	// smaller than that, keep its ranges with the pending ranges, so that
	// a loop over many small sets costs one merge and not one for each.
	// The division keeps a large count from overflowing a 32-bit int.
	if op != layout.Intersect && len(b4)+len(b6) <= (len(b.v4)+len(b.v6))/smallSetFactor {
		b.pendSpans(layout.Spans4(b4), layout.Spans6(b6), op == layout.Subtract)
		return
	}
	b.flush()
	b.v4 = apply4(b.v4, b4, op)
	b.v6 = apply6(b.v6, b6, op)
}

// smallSetFactor sets which sets the builder merges later. A set must be
// this many times smaller than the set of the builder.
const smallSetFactor = 16

// flush applies the pending ranges to v4 and v6. It drops the pending
// arrays, so a copy of the builder made after a build shares no memory that
// a later change writes to.
func (b *IPSetBuilder) flush() {
	b.flush4()
	b.flush6()
}

func (b *IPSetBuilder) flush4() {
	if len(b.pending4) == 0 {
		return
	}
	op := layout.Union
	if b.pendingRemove4 {
		op = layout.Subtract
	}
	b.v4 = apply4(b.v4, layout.FromSpans4(b.pending4), op)
	b.pending4 = nil
}

// flush6 is flush4 for IPv6.
func (b *IPSetBuilder) flush6() {
	if len(b.pending6) == 0 {
		return
	}
	op := layout.Union
	if b.pendingRemove6 {
		op = layout.Subtract
	}
	b.v6 = apply6(b.v6, layout.FromSpans6(b.pending6), op)
	b.pending6 = nil
}

// apply4 returns a op b. It does not run a merge if one side is empty.
func apply4(a, b []uint32, op layout.Op) []uint32 {
	switch {
	case len(a) == 0 && op == layout.Union:
		return b
	case len(a) == 0 || len(b) == 0 && op == layout.Intersect:
		return nil
	case len(b) == 0:
		return a
	}
	return layout.Merge4(a, b, op)
}

// apply6 is apply4 for IPv6.
func apply6(a, b []layout.U128, op layout.Op) []layout.U128 {
	switch {
	case len(a) == 0 && op == layout.Union:
		return b
	case len(a) == 0 || len(b) == 0 && op == layout.Intersect:
		return nil
	case len(b) == 0:
		return a
	}
	return layout.Merge6(a, b, op)
}

// span4 returns the keys of r. r must be a valid IPv4 range.
func span4(r IPRange) layout.Span[uint32] {
	return layout.Span[uint32]{From: layout.Key4(r.from), To: layout.Key4(r.to)}
}

// span6 returns the keys of r. r must be a valid IPv6 range.
func span6(r IPRange) layout.Span[layout.U128] {
	return layout.Span[layout.U128]{From: layout.Key6(r.from), To: layout.Key6(r.to)}
}

// opName returns the first word of the name of the method that makes a
// change.
func opName(remove bool) string {
	if remove {
		return "Remove"
	}
	return "Add"
}
