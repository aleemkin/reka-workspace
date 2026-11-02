// Package resilience implements operational stability controls for upstream LLM providers,
// using a three-state circuit breaker.
//
// # Circuit Breaker
//
// The CircuitBreaker guards against cascading failures when an upstream LLM API
// experiences outages or severe degradation:
//
//   - Closed: Normal operation; failures are counted. If failures reach the configured
//     threshold, the circuit transitions to Open.
//   - Open: All incoming requests are rejected immediately with ErrCircuitOpen without
//     consuming network or rate-limit resources. After the cooldown duration expires,
//     the circuit transitions to Half-Open.
//   - Half-Open: A single canary request is permitted through. If successful, the circuit
//     resets to Closed; if it fails, the circuit re-enters Open for another cooldown window.
//
// # Thread Safety
//
// All types in this package are synchronized and safe for concurrent use across multiple goroutines.
package resilience
