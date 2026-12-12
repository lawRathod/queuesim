package faultsched

import "sync"

// Coverage records queried quanta and active fault kinds in fixed-size
// bitmaps. It is safe for concurrent use; a nil *Coverage is a no-op.
type Coverage struct {
	mu        sync.Mutex
	quantaMs  int64
	horizonMs int64
	nbits     int64
	queried   []uint64
	perKind   map[Kind][]uint64
	queries   int64
}

// NewCoverage returns a recorder covering ceil(horizonMs/quantaMs) quanta.
// A quantaMs below 1 is treated as 1, and a negative horizon as 0.
func NewCoverage(quantaMs, horizonMs int64) *Coverage {
	if quantaMs < 1 {
		quantaMs = 1
	}
	if horizonMs < 0 {
		horizonMs = 0
	}
	// nbits = ceil(horizon/quanta) without overflowing horizon+quanta-1.
	nbits := int64(0)
	if horizonMs > 0 {
		nbits = 1 + (horizonMs-1)/quantaMs
	}
	words := int((nbits + 63) / 64)
	return &Coverage{
		quantaMs:  quantaMs,
		horizonMs: horizonMs,
		nbits:     nbits,
		queried:   make([]uint64, words),
		perKind:   make(map[Kind][]uint64),
	}
}

// Add records one query at queryMs, marking its quantum and each active
// kind. Queries outside the horizon are counted but not marked.
func (c *Coverage) Add(queryMs int64, active []ActiveFault) {
	if c == nil {
		return
	}
	idx := c.QuantumIndex(queryMs)
	activeInRange := idx >= 0 && idx < c.nbits
	c.mu.Lock()
	defer c.mu.Unlock()
	c.queries++
	if !activeInRange {
		return
	}
	bitSet(c.queried, idx)
	for _, af := range active {
		bits := c.perKind[af.Kind]
		if bits == nil {
			bits = make([]uint64, len(c.queried))
			c.perKind[af.Kind] = bits
		}
		bitSet(bits, idx)
	}
}

// Queries returns the number of recorded queries.
func (c *Coverage) Queries() int64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.queries
}

// QueriedQuant returns the sorted quanta that received a query.
func (c *Coverage) QueriedQuant() []int64 {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return quantList(c.queried, c.nbits)
}

// ActiveQuant returns the sorted quanta where kind was active.
func (c *Coverage) ActiveQuant(kind Kind) []int64 {
	if c == nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return quantList(c.perKind[kind], c.nbits)
}

// ActiveFrac returns the fraction of quanta where kind was active.
func (c *Coverage) ActiveFrac(kind Kind) float64 {
	if c == nil {
		return 0
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.nbits == 0 {
		return 0
	}
	return float64(len(quantList(c.perKind[kind], c.nbits))) / float64(c.nbits)
}

// QuantumIndex returns floor(ms/quantaMs), using a 1 ms quantum for nil.
func (c *Coverage) QuantumIndex(ms int64) int64 {
	q := int64(1)
	if c != nil && c.quantaMs > 0 {
		q = c.quantaMs
	}
	return floorDiv(ms, q)
}

// quantList returns the ascending set bit indices up to nbits.
func quantList(bits []uint64, nbits int64) []int64 {
	var out []int64
	for i := int64(0); i < nbits; i++ {
		if bitGet(bits, i) {
			out = append(out, i)
		}
	}
	return out
}

// bitSet sets bit idx in bits.
func bitSet(bits []uint64, idx int64) { bits[idx>>6] |= 1 << uint(idx&63) }

// bitGet reports whether bit idx is set in bits.
func bitGet(bits []uint64, idx int64) bool {
	w := idx >> 6
	if w < 0 || w >= int64(len(bits)) {
		return false
	}
	return bits[w]&(1<<uint(idx&63)) != 0
}

// floorDiv returns floor(a/b) for b > 0.
func floorDiv(a, b int64) int64 {
	d := a / b
	if a%b != 0 && a < 0 {
		d--
	}
	return d
}
