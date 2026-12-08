package graph

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// Download writes the contents of a shared file to w. It uses the
// pre-authenticated download URL when Graph provides one and falls back to
// the /content endpoint otherwise.
func (c *Client) Download(ctx context.Context, shareURL string, item *DriveItem, w io.Writer) (int64, error) {
	if item == nil {
		resolved, err := c.ResolveShare(ctx, shareURL)
		if err != nil {
			return 0, err
		}
		item = resolved
	}
	if item.IsFolder() {
		return 0, fmt.Errorf("the sharing link points to a folder, not a file")
	}
	if !item.IsFile() && item.DisplayName() == "" {
		return 0, fmt.Errorf("the sharing link does not point to a file")
	}

	if link := item.downloadLink(); link != "" {
		return c.downloadFromURL(ctx, link, w)
	}

	token, err := ShareToken(shareURL)
	if err != nil {
		return 0, err
	}
	endpoint := c.BaseURL + "/shares/" + url.PathEscape(token) + "/driveItem/content"
	return c.downloadFromGraph(ctx, endpoint, w)
}

func (c *Client) downloadFromURL(ctx context.Context, downloadURL string, w io.Writer) (int64, error) {
	req, err := c.newRequest(ctx, http.MethodGet, downloadURL, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "*/*")

	c.logf("GET %s", redactURL(downloadURL))
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return 0, decodeAPIError(resp)
	}
	return io.Copy(w, resp.Body)
}

func (c *Client) downloadFromGraph(ctx context.Context, endpoint string, w io.Writer) (int64, error) {
	req, err := c.newRequest(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return 0, err
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	req.Header.Set("Accept", "*/*")

	c.logf("GET %s", endpoint)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return 0, decodeAPIError(resp)
	}
	return io.Copy(w, resp.Body)
}

func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return raw
	}
	u.RawQuery = ""
	u.Fragment = ""
	return strings.TrimSuffix(u.String(), "?")
}
