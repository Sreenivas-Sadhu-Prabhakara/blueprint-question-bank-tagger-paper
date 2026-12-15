package qbank

// A paper has to be reproducible years after it was sat. "Which paper did
// batch A actually sit?" is answered by storing the seed and replaying the
// generation — and that only works if the random number generator produces the
// same sequence on every machine, every Go version and every future release of
// this tool.
//
// math/rand's Source is not promised to keep its sequence forever and its
// Shuffle is an unspecified algorithm, so this tool ships its own: SplitMix64
// (Steele, Lea & Flood, 2014; the fixed-increment generator used to seed
// xoshiro), with a Fisher-Yates shuffle written out in full. Both are a dozen
// lines, both are fully specified here, and neither can be changed out from
// under a stored seed.

// rng is a SplitMix64 generator. Zero is a perfectly good seed for it.
type rng struct{ state uint64 }

func newRNG(seed int64) *rng { return &rng{state: uint64(seed)} }

// next returns the next 64 bits of the stream.
func (r *rng) next() uint64 {
	r.state += 0x9e3779b97f4a7c15
	z := r.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	return z ^ (z >> 31)
}

// intn returns a value in [0, n), without modulo bias. n must be positive.
func (r *rng) intn(n int) int {
	if n <= 1 {
		return 0
	}
	limit := uint64(n)
	// Reject the tail of the 64-bit range that does not divide evenly, so
	// every value in [0, n) is equally likely. The loop runs more than once
	// only for absurdly large n.
	// 2^64 mod limit, written the way unsigned arithmetic allows.
	threshold := (0 - limit) % limit
	for {
		v := r.next()
		if v >= threshold {
			return int(v % limit)
		}
	}
}

// shuffle permutes items in place with Fisher-Yates, taking its randomness
// from this generator. Written out rather than taken from the standard
// library so the permutation for a given seed is fixed by this file.
func shuffle[T any](r *rng, items []T) {
	for i := len(items) - 1; i > 0; i-- {
		j := r.intn(i + 1)
		items[i], items[j] = items[j], items[i]
	}
}
