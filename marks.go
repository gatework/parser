package parser

import (
	"iter"
	"math/bits"
)

// marks tracks independent sets of lines or visible bytes. Padding bits
// remain set so a search cannot step beyond the final item.
type marks struct {
	words    []uint64
	unparsed int
}

func newMarks(n int) marks {
	count := n / 64
	if n%64 != 0 {
		count++
	}
	words := make([]uint64, count)
	if pad := n % 64; pad != 0 {
		words[count-1] = ^uint64(0) << pad
	}
	return marks{words: words, unparsed: n}
}

// nextUnparsed returns the first unparsed index at or after from, or the line
// count when none remains. Words with every flag set are skipped whole.
func (m *marks) nextUnparsed(from, n int) int {
	for from < n {
		w := from / 64
		if free := ^m.words[w] >> (from % 64); free != 0 {
			return from + bits.TrailingZeros64(free)
		}
		from = (w + 1) * 64
	}
	return n
}

// isParsed reports the flag at zero-based index i, which must be in range.
func (m *marks) isParsed(i int) bool {
	return m.words[i/64]&(1<<(i%64)) != 0
}

// setRange sets the flags of the zero-based half-open interval [lo, hi), a
// word at a time, and maintains the unparsed count.
func (m *marks) setRange(lo, hi int, parsed bool) {
	for lo < hi {
		w, shift := lo/64, lo%64
		n := min(64-shift, hi-lo)
		mask := ^uint64(0) >> (64 - n) << shift
		old := m.words[w]
		if parsed {
			m.words[w] = old | mask
			m.unparsed -= bits.OnesCount64(^old & mask)
		} else {
			m.words[w] = old &^ mask
			m.unparsed += bits.OnesCount64(old & mask)
		}
		lo += n
	}
}

// unparsedIndexes yields the zero-based index of every unparsed line in
// order, visiting the clear bits of each flag word. The current word is read
// again after each yield, so flags changed by the consumer affect every index
// not yet visited.
func (m *marks) unparsedIndexes() iter.Seq[int] {
	return func(yield func(int) bool) {
		for w := range m.words {
			free := ^m.words[w]
			for free != 0 {
				bit := bits.TrailingZeros64(free)
				i := w*64 + bit
				if !yield(i) {
					return
				}
				free = ^m.words[w] & (^uint64(0) << bit << 1)
			}
		}
	}
}

// unparsedRuns yields maximal half-open index intervals [lo, hi) of
// consecutive unparsed lines in order. Callers must not change flags while
// ranging over it.
func (m *marks) unparsedRuns() iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		lo, hi := 0, 0
		for w, word := range m.words {
			for free := ^word; free != 0; {
				bit := bits.TrailingZeros64(free)
				length := bits.TrailingZeros64(^(free >> bit))
				start := w*64 + bit
				if start != hi {
					if hi > lo && !yield(lo, hi) {
						return
					}
					lo = start
				}
				hi = start + length
				free &^= ^uint64(0) >> (64 - length) << bit
			}
		}
		if hi > lo {
			yield(lo, hi)
		}
	}
}
