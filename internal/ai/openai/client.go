package openai

import (
	"bytes"
	"io"
	"net/http"

	sdk "github.com/sashabaranov/go-openai"
)

type responseTransport struct{ client *http.Client }
type responseBody struct {
	io.Reader
	io.Closer
}

func (t responseTransport) Do(request *http.Request) (*http.Response, error) {
	response, err := t.client.Do(request)
	if err != nil {
		return response, err
	}
	if response.StatusCode >= 400 {
		raw, readErr := io.ReadAll(io.LimitReader(response.Body, 128<<10))
		_ = response.Body.Close()
		if readErr != nil {
			return nil, readErr
		}
		response.Body = io.NopCloser(bytes.NewReader(raw))
	} else {
		response.Body = responseBody{io.LimitReader(response.Body, 32<<20), response.Body}
	}
	return response, nil
}

func NewResponsesClient(client *http.Client, endpoint, access string) *sdk.Client {
	config := sdk.DefaultConfig(access)
	config.BaseURL = endpoint
	config.HTTPClient = responseTransport{client: client}
	config.EmptyMessagesLimit = 1000
	return sdk.NewClientWithConfig(config)
}
