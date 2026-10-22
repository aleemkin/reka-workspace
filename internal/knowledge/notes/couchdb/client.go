package couchdb

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

const MaxNoteBytes = 5_000_000

type Document struct {
	ID        string   `json:"_id"`
	Rev       string   `json:"_rev,omitempty"`
	Deleted   bool     `json:"_deleted,omitempty"`
	NoteID    string   `json:"note_id,omitempty"`
	Content   string   `json:"content,omitempty"`
	Conflicts []string `json:"_conflicts,omitempty"`
}
type Change struct {
	ID      string   `json:"id"`
	Deleted bool     `json:"deleted"`
	Doc     Document `json:"doc"`
}
type Changes struct {
	Results []Change        `json:"results"`
	LastSeq json.RawMessage `json:"last_seq"`
	Pending int             `json:"pending"`
}
type Client struct {
	base           *url.URL
	user, password string
	HTTP           *http.Client
	provisionMu    sync.Mutex
	provisioned    map[string]bool
}

func New(endpoint, user, password string) (*Client, error) {
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || user == "" || password == "" {
		return nil, fmt.Errorf("COUCHDB_URL must be an HTTP(S) origin and COUCHDB_USER/COUCHDB_PASSWORD are required")
	}
	return &Client{base: u, user: user, password: password, provisioned: map[string]bool{}, HTTP: &http.Client{Timeout: 65 * time.Second, Transport: otelhttp.NewTransport(http.DefaultTransport), CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}, nil
}
func Database(vault string) string {
	h := sha256.Sum256([]byte(vault))
	return "reka_v_" + hex.EncodeToString(h[:])
}
func ValidPath(path string) bool {
	if len(path) > 1024 || !strings.HasSuffix(strings.ToLower(path), ".md") || strings.ContainsAny(path, "\\\x00\r\n") {
		return false
	}
	for _, part := range strings.Split(path, "/") {
		if part == "" || strings.HasPrefix(part, ".") {
			return false
		}
	}
	return true
}
func (c *Client) Request(ctx context.Context, method, path, query string, body io.Reader) (*http.Response, error) {
	u := *c.base
	u.Path, _ = url.PathUnescape(path)
	u.RawPath = path
	u.RawQuery = query
	req, err := http.NewRequestWithContext(ctx, method, u.String(), body)
	if err != nil {
		return nil, err
	}
	req.SetBasicAuth(c.user, c.password)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	return c.HTTP.Do(req)
}
func (c *Client) json(ctx context.Context, method, path, query string, body any, out any, allowed ...int) error {
	var input io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		input = bytes.NewReader(raw)
	}
	resp, err := c.Request(ctx, method, path, query, input)
	if err != nil {
		return fmt.Errorf("CouchDB unavailable")
	}
	defer resp.Body.Close()
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	for _, code := range allowed {
		ok = ok || code == resp.StatusCode
	}
	if !ok {
		return fmt.Errorf("CouchDB returned HTTP %d", resp.StatusCode)
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 32<<20)).Decode(out)
	}
	_, err = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
	return err
}
func (c *Client) Ping(ctx context.Context) error { return c.json(ctx, "GET", "/_up", "", nil, nil) }

func (c *Client) Provision(ctx context.Context, vault string) error {
	c.provisionMu.Lock()
	defer c.provisionMu.Unlock()
	if c.provisioned[vault] {
		return nil
	}
	path := "/" + Database(vault)
	if err := c.json(ctx, "PUT", path, "q=1&n=1", nil, nil, 412); err != nil {
		return err
	}
	if err := c.json(ctx, "PUT", path+"/_security", "", map[string]any{"admins": map[string]any{"names": []string{c.user}, "roles": []string{}}, "members": map[string]any{"names": []string{c.user}, "roles": []string{}}}, nil); err != nil {
		return err
	}
	var design struct {
		Rev      string `json:"_rev"`
		Validate string `json:"validate_doc_update"`
	}
	err := c.json(ctx, "GET", path+"/_design/reka", "", nil, &design)
	if err == nil && design.Validate == validation {
		c.provisioned[vault] = true
		return nil
	}
	doc := map[string]any{"_id": "_design/reka", "language": "javascript", "validate_doc_update": validation}
	if design.Rev != "" {
		doc["_rev"] = design.Rev
	}
	err = c.json(ctx, "PUT", path+"/_design/reka", "", doc, nil, 409)
	if err == nil {
		c.provisioned[vault] = true
	}
	return err
}
func (c *Client) Changes(ctx context.Context, vault, since string, wait bool) (Changes, error) {
	var result Changes
	if since == "" {
		since = "0"
	}
	var token any
	if err := json.Unmarshal([]byte(since), &token); err != nil {
		return result, err
	}
	value := fmt.Sprint(token)
	q := url.Values{"since": {value}, "include_docs": {"true"}, "conflicts": {"true"}, "limit": {"1"}}
	if wait {
		q.Set("feed", "longpoll")
		q.Set("timeout", "25000")
		q.Set("heartbeat", "10000")
	}
	err := c.json(ctx, "GET", "/"+Database(vault)+"/_changes", q.Encode(), nil, &result)
	return result, err
}

const validation = `function(doc, old, user) {
 if (doc._id.indexOf('_design/') === 0) { if (user.roles.indexOf('_admin') < 0) throw({forbidden:'Design documents are private'}); return; }
 if (unescape(encodeURIComponent(doc._id)).length > 1024 || !/\.md$/i.test(doc._id) || /[\\\u0000\r\n]/.test(doc._id) || doc._id.split('/').some(function(p){return !p || p[0] === '.';})) throw({forbidden:'Invalid Markdown path'});
 if (doc._attachments) throw({forbidden:'Only Markdown text is supported'});
 if (doc._deleted) return;
 if (typeof doc.note_id !== 'string' || !/^[a-zA-Z0-9-]{1,128}$/.test(doc.note_id) || typeof doc.content !== 'string' || unescape(encodeURIComponent(doc.content)).length > 5000000) throw({forbidden:'Invalid Markdown document'});
}`
