package fakes

import (
	"fmt"
	"sync"

	"github.com/aleemkin/reka-core/internal/domain/model"
)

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

var _ model.IDGen = (*FakeIDGen)(nil)
