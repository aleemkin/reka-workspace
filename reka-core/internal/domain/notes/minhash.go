package notes

import (
	"encoding/binary"
	"math"
	"strings"
)

// MinHashSize specifies the number of pseudo-random permutations used to construct
// the MinHash signature. Per the database schema specification, 64 permutations
// (64 × uint32 = 256 bytes per signature) are stored as a binary BLOB.
//
// With k = 64 permutations, the theoretical standard error of the estimated Jaccard
// similarity is 1 / sqrt(k) = 1 / sqrt(64) = 12.5%, providing an optimal balance
// between compact database storage and accurate note similarity detection.
const MinHashSize = 64

// MinHash computes a 64-permutation MinHash signature over 3-word shingles derived
// from normalized note content.
//
// Process:
//  1. Text is normalized and split into overlapping 3-word shingles (word tri-grams).
//  2. A signature vector of 64 uint32 slots is initialized to MaxUint32.
//  3. For every unique shingle and for each permutation slot i in [0, 63], an FNV-1a
//     hash is computed. If hash(shingle, i) < signature[i], the slot is updated.
//  4. The 64 uint32 values are packed into a 256-byte slice in little-endian byte order.
func MinHash(content string) []byte {
	shingles := threeWordShingles(Normalize(content))

	sig := make([]uint32, MinHashSize)
	for i := range sig {
		sig[i] = math.MaxUint32
	}

	for shingle := range shingles {
		for i := 0; i < MinHashSize; i++ {
			h := hashShingle(shingle, uint32(i))
			if h < sig[i] {
				sig[i] = h
			}
		}
	}

	// Pack 64 uint32 values into little-endian byte slice (256 bytes total)
	buf := make([]byte, MinHashSize*4)
	for i, v := range sig {
		binary.LittleEndian.PutUint32(buf[i*4:], v)
	}
	return buf
}

// JaccardSimilarity estimates the Jaccard similarity coefficient J(A, B) = |A ∩ B| / |A ∪ B|
// between two note shingle sets using their pre-computed 256-byte MinHash signatures.
//
// In MinHash theory: P(MinHash(A)_i == MinHash(B)_i) = J(A, B).
// The fraction of matching slots across all 64 permutations is an unbiased estimator
// of the true Jaccard similarity.
func JaccardSimilarity(a, b []byte) float64 {
	if len(a) != MinHashSize*4 || len(b) != MinHashSize*4 {
		return 0.0
	}

	matches := 0
	for i := 0; i < MinHashSize; i++ {
		av := binary.LittleEndian.Uint32(a[i*4:])
		bv := binary.LittleEndian.Uint32(b[i*4:])
		if av == bv {
			matches++
		}
	}
	return float64(matches) / float64(MinHashSize)
}

// threeWordShingles extracts all overlapping 3-word shingles (word tri-grams) from
// a text string into a set of unique string tokens.
// Example: "the quick brown fox" -> {"the quick brown", "quick brown fox"}.
func threeWordShingles(text string) map[string]struct{} {
	words := strings.Fields(text)
	set := make(map[string]struct{}, len(words))
	for i := 0; i+2 < len(words); i++ {
		shingle := words[i] + " " + words[i+1] + " " + words[i+2]
		set[shingle] = struct{}{}
	}
	return set
}

// hashShingle hashes a shingle under the i-th permutation.
// It uses an FNV-1a 32-bit basis mixed with the permutation index multiplier
// to simulate 64 independent universal hash functions.
func hashShingle(shingle string, perm uint32) uint32 {
	h := uint32(2166136261) ^ (perm * 16777619)
	for i := 0; i < len(shingle); i++ {
		h ^= uint32(shingle[i])
		h *= 16777619
	}
	return h
}
