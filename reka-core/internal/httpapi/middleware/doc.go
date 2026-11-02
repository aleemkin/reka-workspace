// Package middleware provides standard HTTP pipeline middlewares for the Reka core server,
// including constant-time Bearer token authentication, CORS header management, structured
// request logging, and panic recovery.
//
// # Middlewares
//
//   - BearerAuth: Validates incoming Authorization Bearer tokens against the server ID using
//     subtle.ConstantTimeCompare to eliminate timing attack vectors.
//   - CORS: Injects Cross-Origin Resource Sharing headers for local web clients and Obsidian plugins.
//   - RequestLogger: Emits structured slog records capturing request method, path, remote IP,
//     status code, latency duration, and response bytes.
//   - Recovery: Recovers from unhandled panics, logs stack traces, and returns structured JSON
//     error responses with HTTP 500 status.
package middleware
