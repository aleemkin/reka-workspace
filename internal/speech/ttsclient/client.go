package ttsclient

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	origin string
	http   *http.Client
}

func New(origin string) *Client {
	if origin == "" {
		return nil
	}
	return &Client{
		origin: strings.TrimRight(origin, "/"),
		http: &http.Client{
			Timeout: 75 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

func (c *Client) Preview(ctx context.Context, voice string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.origin+"/previews/"+voice, nil)
	if err != nil {
		return nil, err
	}
	return c.http.Do(req)
}

func (c *Client) Synthesize(ctx context.Context, account, text, voice string) (*http.Response, error) {
	form := url.Values{"text": {text}, "voice": {voice}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.origin+"/tts", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("X-Reka-Account", account)
	return c.http.Do(req)
}
