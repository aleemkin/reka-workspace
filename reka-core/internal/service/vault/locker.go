package vault

import (
	"sync"
)

// LockManager guarantees that only one write operation executes at a time for any given vault.
type LockManager struct {
	mu    sync.Mutex
	locks map[string]*vaultLockEntry
}

type vaultLockEntry struct {
	mu       sync.Mutex
	refCount int
}

// NewLockManager constructs a new instance of LockManager.
func NewLockManager() *LockManager {
	return &LockManager{
		locks: make(map[string]*vaultLockEntry),
	}
}

// Lock acquires an exclusive write lock for the given vault ID and returns a release function.
func (m *LockManager) Lock(vaultID string) func() {
	m.mu.Lock()
	entry, ok := m.locks[vaultID]
	if !ok {
		entry = &vaultLockEntry{}
		m.locks[vaultID] = entry
	}
	entry.refCount++
	m.mu.Unlock()

	entry.mu.Lock()

	return func() {
		entry.mu.Unlock()
		m.mu.Lock()
		entry.refCount--
		if entry.refCount <= 0 {
			delete(m.locks, vaultID)
		}
		m.mu.Unlock()
	}
}
