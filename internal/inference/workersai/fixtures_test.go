package workersai

import (
	"context"
	"encoding/binary"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
)

// fakeAdmission mimics Commerce: it hands out accounts in order, skipping
// excluded or cooling ones, and records every reservation and settlement.
type fakeAdmission struct {
	mu          sync.Mutex
	accounts    []string
	mode        string
	checkpoints bool
	reserved    []commerce.WorkersAIReservation
	settled     map[string]string
	usage       map[string]commerce.UsageReport
	failures    map[string]string
	calls       map[string]*commerce.Call
	latest      *commerce.Call
}

func newAdmission(accounts ...string) *fakeAdmission {
	return &fakeAdmission{accounts: accounts, mode: commerce.ModeShadow, settled: map[string]string{}, usage: map[string]commerce.UsageReport{}, failures: map[string]string{}, calls: map[string]*commerce.Call{}}
}

func (f *fakeAdmission) WorkersAIReserve(_ context.Context, r commerce.WorkersAIReservation) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, account := range f.accounts {
		if !slices.Contains(r.ExcludeAccounts, account) && f.failures[account] == "" {
			f.reserved = append(f.reserved, r)
			return account, nil
		}
	}
	return "", &commerce.RetryError{At: time.Now().Add(time.Minute)}
}

func (f *fakeAdmission) WorkersAISettle(_ context.Context, id, outcome string, usage commerce.UsageReport) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settled[id], f.usage[id] = outcome, usage
	return nil
}

func (f *fakeAdmission) WorkersAIReportFailure(_ context.Context, account, reason string, _ time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.failures[account] = reason
	return nil
}

func (f *fakeAdmission) LookupCall(_ context.Context, _, logicalID, _ string) (*commerce.Call, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[logicalID], nil
}

func (f *fakeAdmission) LatestCall(context.Context, string, string, string) (*commerce.Call, error) {
	return f.latest, nil
}

func (f *fakeAdmission) HasCheckpoints() bool { return f.checkpoints }
func (f *fakeAdmission) Mode() string         { return f.mode }

func testAccounts(names ...string) []pool.Account {
	var out []pool.Account
	for i, name := range names {
		out = append(out, pool.Account{Name: name, AccountID: string(rune('a'+i)) + "0000000000000000000000000000000", APIToken: "token-" + name, Weight: 1})
	}
	return out
}

func wav(seconds int) []byte {
	w := make([]byte, 44+32000*seconds)
	copy(w, "RIFF")
	binary.LittleEndian.PutUint32(w[4:8], uint32(len(w)-8))
	copy(w[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(w[16:20], 16)
	binary.LittleEndian.PutUint16(w[20:22], 1)
	binary.LittleEndian.PutUint16(w[22:24], 1)
	binary.LittleEndian.PutUint32(w[24:28], 16000)
	binary.LittleEndian.PutUint32(w[28:32], 32000)
	binary.LittleEndian.PutUint16(w[32:34], 2)
	binary.LittleEndian.PutUint16(w[34:36], 16)
	copy(w[36:], "data")
	binary.LittleEndian.PutUint32(w[40:44], uint32(len(w)-44))
	return w
}

func mustClient(t *testing.T, url string, names ...string) *Client {
	t.Helper()
	c, err := NewClient(testAccounts(names...), url)
	if err != nil {
		t.Fatal(err)
	}
	return c
}
