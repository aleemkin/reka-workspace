package gemini

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/aleemkin/reka-inference/internal/provider/resilience"
)

// Config models a Gemini project. All keys must belong to this one project;
// adding keys changes failover availability, never the quota capacity.
type Config struct {
	APIKeys        []string
	Model          string
	AllowedModels  []string
	Project        string
	CircuitBreaker *resilience.CircuitBreaker
	ProjectRPM     int // Admission rate for the entire project/model, shared by all API keys.
	Ledger         *Ledger
}

type Provider struct {
	pool      *clientPool
	model     string
	allowed   map[string]bool
	project   string
	circuit   *resilience.CircuitBreaker
	ledger    *Ledger
	stopCh    chan struct{}
	active    sync.WaitGroup
	lifecycle sync.Mutex
	closed    bool
	closeOnce sync.Once
	closeErr  error
}

func NewProvider(ctx context.Context, cfg Config) (*Provider, error) {
	if cfg.ProjectRPM <= 0 || cfg.ProjectRPM > 60000 {
		return nil, errors.New("project RPM must be between 1 and 60000")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, errors.New("gemini model is required")
	}
	if cfg.Ledger == nil {
		return nil, errors.New("persistent quota and usage ledger is required")
	}
	if cfg.Project == "" {
		cfg.Project = "local"
	}
	pool, err := newClientPool(ctx, cfg.APIKeys)
	if err != nil {
		return nil, fmt.Errorf("initialize Gemini client pool: %w", err)
	}
	allowed := map[string]bool{cfg.Model: true}
	for _, model := range cfg.AllowedModels {
		if strings.TrimSpace(model) != "" {
			allowed[model] = true
		}
	}
	if cfg.CircuitBreaker == nil {
		cfg.CircuitBreaker = resilience.NewCircuitBreaker(15, 15*time.Second)
	}
	g := &Provider{pool: pool, model: cfg.Model, allowed: allowed, project: cfg.Project, circuit: cfg.CircuitBreaker, ledger: cfg.Ledger, stopCh: make(chan struct{})}

	return g, nil
}

func (g *Provider) Close() error {
	g.closeOnce.Do(func() {
		g.lifecycle.Lock()
		g.closed = true
		close(g.stopCh)
		g.lifecycle.Unlock()
		g.active.Wait()
		g.closeErr = g.ledger.Close()
	})
	return g.closeErr
}
