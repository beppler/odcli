// Package graph implements the small subset of the Microsoft Graph API that
// odcli needs: resolving sharing links, downloading an item, and uploading a
// file to a folder.
package graph

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const userAgent = "odcli/1.0"

// Client talks to Microsoft Graph using a bearer token.
type Client struct {
	BaseURL string
	Token   string
	HTTP    *http.Client
	Logf    func(format string, args ...any)

	// These exist so tests can exercise the resumable upload path with small
	// files. The zero values select the production defaults.
	simpleUploadLimit int64
	uploadChunkSize   int
}

// NewClient creates a Graph client for baseURL (for example
// https://graph.microsoft.com/v1.0).
func NewClient(baseURL, token string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"),
		Token:   token,
		HTTP:    http.DefaultClient,
	}
}

// APIError describes a non-2xx response from Microsoft Graph.
type APIError struct {
	StatusCode int
	Code       string
	Message    string
	Body       string
}

func (e *APIError) Error() string {
	if e.Code != "" && e.Message != "" {
		return fmt.Sprintf("Microsoft Graph returned %d %s: %s", e.StatusCode, e.Code, e.Message)
	}
	if e.Message != "" {
		return fmt.Sprintf("Microsoft Graph returned %d: %s", e.StatusCode, e.Message)
	}
	if e.Body != "" {
		return fmt.Sprintf("Microsoft Graph returned %d: %s", e.StatusCode, e.Body)
	}
	return fmt.Sprintf("Microsoft Graph returned %d %s", e.StatusCode, http.StatusText(e.StatusCode))
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

func (c *Client) logf(format string, args ...any) {
	if c.Logf != nil {
		c.Logf(format, args...)
	}
}

func (c *Client) newRequest(ctx context.Context, method, endpoint string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", userAgent)
	return req, nil
}

func (c *Client) do(ctx context.Context, method, endpoint string, body io.Reader, contentType string, authenticate bool) (*http.Response, error) {
	req, err := c.newRequest(ctx, method, endpoint, body)
	if err != nil {
		return nil, err
	}
	if authenticate {
		if c.Token == "" {
			return nil, fmt.Errorf("no Microsoft Graph access token")
		}
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("Accept", "application/json")

	c.logf("%s %s", method, endpoint)
	return c.httpClient().Do(req)
}

// doJSON performs a request and decodes a JSON response into out.
func (c *Client) doJSON(ctx context.Context, method, endpoint string, body io.Reader, contentType string, out any) error {
	resp, err := c.do(ctx, method, endpoint, body, contentType, true)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return decodeAPIError(resp)
	}
	if out == nil {
		_, _ = io.Copy(io.Discard, resp.Body)
		return nil
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out); err != nil {
		return fmt.Errorf("decode Microsoft Graph response: %w", err)
	}
	return nil
}

func decodeAPIError(resp *http.Response) error {
	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if readErr != nil {
		return fmt.Errorf("read Microsoft Graph error response: %w", readErr)
	}

	var envelope struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	apiErr := &APIError{StatusCode: resp.StatusCode, Body: strings.TrimSpace(string(body))}
	if err := json.Unmarshal(body, &envelope); err == nil {
		apiErr.Code = envelope.Error.Code
		apiErr.Message = envelope.Error.Message
	}
	return apiErr
}
