package couchdb

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
)

func (c *Client) Proxy(w http.ResponseWriter, r *http.Request, vault, tail string) {
	if !replicationMethod(r.Method, tail) {
		http.Error(w, "replication operation is not allowed", http.StatusForbidden)
		return
	}
	if err := c.Provision(r.Context(), vault); err != nil {
		http.Error(w, "note storage unavailable", http.StatusServiceUnavailable)
		return
	}
	var body io.Reader
	if r.Body != nil {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<20))
		if err != nil {
			http.Error(w, "replication request too large", http.StatusRequestEntityTooLarge)
			return
		}
		if r.Method == "PUT" && ValidPath(strings.TrimPrefix(tail, "/")) {
			if !validDocument(raw, strings.TrimPrefix(tail, "/")) {
				http.Error(w, "invalid Markdown document", 400)
				return
			}
		}
		if r.Method == "POST" && tail == "/_bulk_docs" {
			var batch struct {
				Docs []json.RawMessage `json:"docs"`
			}
			if json.Unmarshal(raw, &batch) != nil || len(batch.Docs) > 100 {
				http.Error(w, "invalid replication batch", 400)
				return
			}
			for _, doc := range batch.Docs {
				if !validDocument(doc, "") {
					http.Error(w, "invalid Markdown document", 400)
					return
				}
			}
		}
		body = bytes.NewReader(raw)
	}
	target := "/" + Database(vault) + tail
	if ValidPath(strings.TrimPrefix(tail, "/")) {
		target = "/" + Database(vault) + "/" + url.PathEscape(strings.TrimPrefix(tail, "/"))
	}
	resp, err := c.Request(r.Context(), r.Method, target, r.URL.RawQuery, body)
	if err != nil {
		http.Error(w, "note storage unavailable", http.StatusServiceUnavailable)
		return
	}
	defer resp.Body.Close()
	for _, name := range []string{"Content-Type", "ETag", "Cache-Control"} {
		if value := resp.Header.Get(name); value != "" {
			w.Header().Set(name, value)
		}
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
func replicationMethod(method, tail string) bool {
	if strings.Contains(tail, "\\") || strings.Contains(tail, "\x00") || strings.Contains(tail, "//") {
		return false
	}
	if tail == "" || tail == "/" {
		return method == "GET" || method == "HEAD"
	}
	if !strings.HasPrefix(tail, "/") {
		return false
	}
	name := strings.TrimPrefix(tail, "/")
	if strings.HasPrefix(name, "_local/") {
		return (method == "GET" || method == "PUT" || method == "DELETE") && !strings.Contains(strings.TrimPrefix(name, "_local/"), "/")
	}
	switch name {
	case "_changes", "_all_docs":
		return method == "GET" || method == "POST"
	case "_revs_diff", "_bulk_get", "_bulk_docs", "_ensure_full_commit":
		return method == "POST"
	}
	return ValidPath(name) && (method == "GET" || method == "HEAD" || method == "PUT" || method == "DELETE")
}

var noteIdentity = regexp.MustCompile(`^[a-zA-Z0-9-]{1,128}$`)

func validDocument(raw []byte, path string) bool {
	var doc struct {
		Document
		Attachments json.RawMessage `json:"_attachments"`
	}
	if json.Unmarshal(raw, &doc) != nil || !ValidPath(doc.ID) || path != "" && doc.ID != path || len(doc.Attachments) > 0 {
		return false
	}
	return doc.Deleted || noteIdentity.MatchString(doc.NoteID) && len(doc.Content) <= MaxNoteBytes
}
