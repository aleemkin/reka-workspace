package httputil

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

// DefaultMaxBodyBytes is the default maximum payload size permitted for JSON endpoints (4 MB).
const DefaultMaxBodyBytes = 4 * 1024 * 1024

// DecodeJSON reads and deserializes the request body into target struct v with a default 4MB payload limit.
func DecodeJSON(w http.ResponseWriter, r *http.Request, v any) error {
	return DecodeJSONWithLimit(w, r, v, DefaultMaxBodyBytes)
}

// DecodeJSONWithLimit reads and deserializes the request body into target struct v, enforcing maxBytes limit.
func DecodeJSONWithLimit(w http.ResponseWriter, r *http.Request, v any, maxBytes int64) error {
	if r.Body == nil {
		return fmt.Errorf("missing request body")
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return err
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		if err != nil {
			return err
		}
		return fmt.Errorf("request body must contain a single JSON value")
	}
	return nil
}

// QueryInt extracts an integer query parameter by key, falling back to defaultVal on absence or parse failure.
func QueryInt(r *http.Request, key string, defaultVal int) int {
	valStr := r.URL.Query().Get(key)
	if valStr == "" {
		return defaultVal
	}
	val, err := strconv.Atoi(valStr)
	if err != nil {
		return defaultVal
	}
	return val
}

// QueryInt64 extracts an int64 query parameter by key, falling back to defaultVal on absence or parse failure.
func QueryInt64(r *http.Request, key string, defaultVal int64) int64 {
	valStr := r.URL.Query().Get(key)
	if valStr == "" {
		return defaultVal
	}
	val, err := strconv.ParseInt(valStr, 10, 64)
	if err != nil {
		return defaultVal
	}
	return val
}
