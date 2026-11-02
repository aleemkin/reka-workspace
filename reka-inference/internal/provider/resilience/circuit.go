package resilience

import (
	"errors"
	"sync"
	"time"
)

// ErrCircuitOpen is returned when a request is not permitted.
var ErrCircuitOpen = errors.New("circuit breaker is open; external provider temporarily unavailable")

// CircuitState represents the circuit breaker's state.
type CircuitState string

const (
	StateClosed   CircuitState = "CLOSED"
	StateOpen     CircuitState = "OPEN"
	StateHalfOpen CircuitState = "HALF_OPEN"
)

// CircuitBreaker prevents repeated calls to a failing provider.
type CircuitBreaker struct {
	mu            sync.Mutex
	state         CircuitState
	failures      int
	threshold     int
	cooldown      time.Duration
	openedAt      time.Time
	probeInFlight bool
	generation    uint64
}

// Permit represents one authorized request.
type Permit struct {
	breaker    *CircuitBreaker
	generation uint64
	once       sync.Once
}

// NewCircuitBreaker creates a circuit breaker.
func NewCircuitBreaker(threshold int, cooldown time.Duration) *CircuitBreaker {
	if threshold < 1 {
		threshold = 1
	}
	if cooldown < 0 {
		cooldown = 0
	}

	return &CircuitBreaker{
		state:     StateClosed,
		threshold: threshold,
		cooldown:  cooldown,
	}
}

// Allow checks whether a request may proceed.
func (c *CircuitBreaker) Allow() (*Permit, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	switch c.state {
	case StateOpen:
		if time.Since(c.openedAt) < c.cooldown {
			return nil, ErrCircuitOpen
		}

		c.state = StateHalfOpen
		c.generation++

	case StateHalfOpen:
		if c.probeInFlight {
			return nil, ErrCircuitOpen
		}

	case StateClosed:
		// Requests are allowed normally.
	}

	isProbe := c.state == StateHalfOpen
	if isProbe {
		c.probeInFlight = true
	}

	return &Permit{
		breaker:    c,
		generation: c.generation,
	}, nil
}

// Success records a successful request.
func (p *Permit) Success() {
	p.finish(true)
}

// Failure records a failed request.
func (p *Permit) Failure() {
	p.finish(false)
}

func (p *Permit) finish(success bool) {
	p.once.Do(func() {
		c := p.breaker

		c.mu.Lock()
		defer c.mu.Unlock()

		// Ignore results from requests authorized under an older state.
		if p.generation != c.generation {
			return
		}

		if c.state == StateHalfOpen {
			c.probeInFlight = false

			if success {
				c.state = StateClosed
				c.failures = 0
				c.generation++
			} else {
				c.open()
			}
			return
		}

		if c.state != StateClosed {
			return
		}

		if success {
			c.failures = 0
			return
		}

		c.failures++
		if c.failures >= c.threshold {
			c.open()
		}
	})
}

// Release gives up a permit without recording a result.
func (p *Permit) Release() {
	p.once.Do(func() {
		c := p.breaker

		c.mu.Lock()
		defer c.mu.Unlock()

		if p.generation == c.generation &&
			c.state == StateHalfOpen {
			c.probeInFlight = false
		}
	})
}

func (c *CircuitBreaker) open() {
	c.state = StateOpen
	c.openedAt = time.Now()
	c.probeInFlight = false
	c.generation++
}

// State returns the current circuit state.
func (c *CircuitBreaker) State() CircuitState {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.state
}
