package model

import (
	"crypto/rand"
	"fmt"
	"io"
	"sync"
	"time"
)

type IDGen interface {
	NewID() string
}

const crockfordAlphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"

type ULIDGen struct {
	mu      sync.Mutex
	entropy io.Reader
}

func NewULIDGen() *ULIDGen {
	return &ULIDGen{entropy: rand.Reader}
}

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
