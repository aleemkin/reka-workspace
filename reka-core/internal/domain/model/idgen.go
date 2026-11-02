package model

import (
	"crypto/rand"
	"fmt"
	"io"
	"sync"
	"time"
)

// IDGen abstracts unique identifier generation across domain entities.
type IDGen interface {
	// NewID generates and returns a new unique identifier string.
	NewID() string
}

// crockfordAlphabet is the 32-character Crockford Base32 encoding alphabet.
const crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

// ULIDGen implements pure-Go generation of Universally Unique Lexicographically Sortable Identifiers.
//
// Structure (128 bits total, encoded into 26 Base32 characters):
// - 48 bits: Unix millisecond timestamp (10 Crockford characters, good until 10889 AD)
// - 80 bits: Cryptographically secure randomness (16 Crockford characters)
type ULIDGen struct {
	mu      sync.Mutex
	entropy io.Reader
}

// NewULIDGen creates a thread-safe ULID generator using crypto/rand as the entropy source.
func NewULIDGen() *ULIDGen {
	return &ULIDGen{entropy: rand.Reader}
}

// NewID generates a new 26-character Crockford Base32 ULID string.
func (g *ULIDGen) NewID() string {
	g.mu.Lock()
	defer g.mu.Unlock()

	now := time.Now().UTC()
	ms := uint64(now.UnixMilli())

	var entropy [10]byte
	if _, err := io.ReadFull(g.entropy, entropy[:]); err != nil {
		panic(fmt.Sprintf("crypto/rand failure: %v", err))
	}

	var dst [26]byte
	// 48-bit timestamp (10 characters, 5 bits each)
	dst[0] = crockfordAlphabet[(ms>>45)&31]
	dst[1] = crockfordAlphabet[(ms>>40)&31]
	dst[2] = crockfordAlphabet[(ms>>35)&31]
	dst[3] = crockfordAlphabet[(ms>>30)&31]
	dst[4] = crockfordAlphabet[(ms>>25)&31]
	dst[5] = crockfordAlphabet[(ms>>20)&31]
	dst[6] = crockfordAlphabet[(ms>>15)&31]
	dst[7] = crockfordAlphabet[(ms>>10)&31]
	dst[8] = crockfordAlphabet[(ms>>5)&31]
	dst[9] = crockfordAlphabet[ms&31]

	// 80-bit entropy (16 characters, 5 bits each)
	dst[10] = crockfordAlphabet[(entropy[0]>>3)&31]
	dst[11] = crockfordAlphabet[((entropy[0]&7)<<2)|((entropy[1]>>6)&3)]
	dst[12] = crockfordAlphabet[(entropy[1]>>1)&31]
	dst[13] = crockfordAlphabet[((entropy[1]&1)<<4)|((entropy[2]>>4)&15)]
	dst[14] = crockfordAlphabet[((entropy[2]&15)<<1)|((entropy[3]>>7)&1)]
	dst[15] = crockfordAlphabet[(entropy[3]>>2)&31]
	dst[16] = crockfordAlphabet[((entropy[3]&3)<<3)|((entropy[4]>>5)&7)]
	dst[17] = crockfordAlphabet[entropy[4]&31]

	dst[18] = crockfordAlphabet[(entropy[5]>>3)&31]
	dst[19] = crockfordAlphabet[((entropy[5]&7)<<2)|((entropy[6]>>6)&3)]
	dst[20] = crockfordAlphabet[(entropy[6]>>1)&31]
	dst[21] = crockfordAlphabet[((entropy[6]&1)<<4)|((entropy[7]>>4)&15)]
	dst[22] = crockfordAlphabet[((entropy[7]&15)<<1)|((entropy[8]>>7)&1)]
	dst[23] = crockfordAlphabet[(entropy[8]>>2)&31]
	dst[24] = crockfordAlphabet[((entropy[8]&3)<<3)|((entropy[9]>>5)&7)]
	dst[25] = crockfordAlphabet[entropy[9]&31]

	return string(dst[:])
}

// FakeIDGen generates deterministic, sequentially numbered IDs for testing.
type FakeIDGen struct {
	mu     sync.Mutex
	prefix string
	seq    int
}

// NewFakeIDGen creates a FakeIDGen with the given string prefix.
func NewFakeIDGen(prefix string) *FakeIDGen {
	return &FakeIDGen{prefix: prefix}
}

// NewID returns the next sequential ID with formatted zero-padded index (e.g. "prefix_0001").
func (g *FakeIDGen) NewID() string {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq++
	return fmt.Sprintf("%s%04d", g.prefix, g.seq)
}
