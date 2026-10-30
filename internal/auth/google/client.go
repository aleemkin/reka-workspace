package google

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"golang.org/x/oauth2"
	"golang.org/x/oauth2/endpoints"
)

// HTTPClient communicates with Google's OAuth 2.0 endpoints and UserInfo API.
type HTTPClient struct {
	ClientID     string
	ClientSecret string
	RedirectURL  string
	HTTPClient   *http.Client
	Endpoint     oauth2.Endpoint
	UserInfoURL  string
}

// Option configures optional parameters for HTTPClient.
type Option func(*HTTPClient)

// WithHTTPClient overrides the default HTTP client used for requests.
func WithHTTPClient(client *http.Client) Option {
	return func(c *HTTPClient) {
		if client != nil {
			c.HTTPClient = client
		}
	}
}

// WithEndpoint overrides the default OAuth2 endpoints.
func WithEndpoint(endpoint oauth2.Endpoint) Option {
	return func(c *HTTPClient) {
		c.Endpoint = endpoint
	}
}

// WithUserInfoURL overrides the default Google UserInfo URL.
func WithUserInfoURL(url string) Option {
	return func(c *HTTPClient) {
		c.UserInfoURL = url
	}
}

// NewClient constructs a new Google OAuth API client.
func NewClient(clientID, clientSecret, redirectURL string, opts ...Option) *HTTPClient {
	c := &HTTPClient{
		ClientID:     clientID,
		ClientSecret: clientSecret,
		RedirectURL:  redirectURL,
		HTTPClient:   &http.Client{Timeout: 10 * time.Second},
		Endpoint:     endpoints.Google,
		UserInfoURL:  "https://www.googleapis.com/oauth2/v3/userinfo",
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

func (c *HTTPClient) config() *oauth2.Config {
	return &oauth2.Config{
		ClientID:     c.ClientID,
		ClientSecret: c.ClientSecret,
		RedirectURL:  c.RedirectURL,
		Endpoint:     c.Endpoint,
		Scopes:       []string{"openid", "email", "profile"},
	}
}

// AuthCodeURL constructs the Google authorization code URL with PKCE challenge.
func (c *HTTPClient) AuthCodeURL(state, codeChallenge string) string {
	return c.config().AuthCodeURL(state, oauth2.AccessTypeOffline,
		oauth2.SetAuthURLParam("prompt", "select_account"),
		oauth2.SetAuthURLParam("code_challenge", codeChallenge),
		oauth2.SetAuthURLParam("code_challenge_method", "S256"))
}

// Exchange exchanges the authorization code and verifier for tokens.
func (c *HTTPClient) Exchange(ctx context.Context, code, codeVerifier string) (*Tokens, error) {
	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.HTTPClient)
	token, err := c.config().Exchange(ctx, code, oauth2.VerifierOption(codeVerifier))
	if err != nil {
		return nil, fmt.Errorf("google token exchange failed: %w", err)
	}
	idToken, _ := token.Extra("id_token").(string)
	return &Tokens{
		AccessToken: token.AccessToken,
		IDToken:     idToken,
		TokenType:   token.TokenType,
		ExpiresIn:   int(time.Until(token.Expiry).Seconds()),
	}, nil
}

// UserInfo retrieves the authenticated user's profile from Google's UserInfo API.
func (c *HTTPClient) UserInfo(ctx context.Context, accessToken string) (*UserInfo, error) {
	endpoint := c.UserInfoURL
	if endpoint == "" {
		endpoint = "https://www.googleapis.com/oauth2/v3/userinfo"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("creating userinfo request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("executing userinfo request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, fmt.Errorf("reading userinfo response: %w", err)
	}

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("google userinfo request failed (%d)", resp.StatusCode)
	}

	var info UserInfo
	if err := json.Unmarshal(body, &info); err != nil {
		return nil, fmt.Errorf("parsing userinfo json: %w", err)
	}

	return &info, nil
}
