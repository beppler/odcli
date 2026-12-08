package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

const (
	defaultSimpleUploadLimit = 4 * 1024 * 1024
	defaultUploadChunkSize   = 10 * 1024 * 1024
	// Microsoft requires chunks (except the last one) to be multiples of
	// 320 KiB.
	uploadChunkMultiple = 320 * 1024
)

// UploadFile uploads localPath into the folder identified by driveID and
// folderID. conflict is one of "replace", "rename", or "fail".
func (c *Client) UploadFile(ctx context.Context, driveID, folderID, name, localPath, conflict string) (*DriveItem, error) {
	if err := validateRemoteName(name); err != nil {
		return nil, err
	}
	switch conflict {
	case "":
		conflict = "replace"
	case "replace", "rename", "fail":
	default:
		return nil, fmt.Errorf("invalid conflict behavior %q: use replace, rename, or fail", conflict)
	}

	file, info, err := openLocalFile(localPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	base := c.itemURL(driveID, folderID, name)
	contentURL := base + "/content?@microsoft.graph.conflictBehavior=" + url.QueryEscape(conflict)
	sessionURL := base + "/createUploadSession"

	return c.upload(ctx, file, name, info.Size(), contentURL, sessionURL, conflict)
}

// ReplaceFile replaces the contents of an existing file, keeping its name.
func (c *Client) ReplaceFile(ctx context.Context, driveID, itemID, name, localPath string) (*DriveItem, error) {
	file, info, err := openLocalFile(localPath)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	base := c.BaseURL + "/drives/" + url.PathEscape(driveID) + "/items/" + url.PathEscape(itemID)
	return c.upload(ctx, file, name, info.Size(), base+"/content", base+"/createUploadSession", "")
}

func openLocalFile(path string) (*os.File, os.FileInfo, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	if info.IsDir() {
		file.Close()
		return nil, nil, fmt.Errorf("%s is a directory", path)
	}
	return file, info, nil
}

func (c *Client) upload(ctx context.Context, file *os.File, name string, size int64, contentURL, sessionURL, conflict string) (*DriveItem, error) {
	if size <= c.maxSimpleUpload() {
		return c.simpleUpload(ctx, file, name, contentURL, size)
	}
	return c.sessionUpload(ctx, file, name, sessionURL, conflict, size)
}

func (c *Client) maxSimpleUpload() int64 {
	if c.simpleUploadLimit > 0 {
		return c.simpleUploadLimit
	}
	return defaultSimpleUploadLimit
}

func (c *Client) chunkSize() int {
	size := c.uploadChunkSize
	if size <= 0 {
		size = defaultUploadChunkSize
	}
	if size%uploadChunkMultiple != 0 {
		// Keep the implementation safe even if a custom value is supplied.
		size = ((size / uploadChunkMultiple) + 1) * uploadChunkMultiple
	}
	return size
}

func (c *Client) simpleUpload(ctx context.Context, file *os.File, name, endpoint string, size int64) (*DriveItem, error) {
	req, err := c.newRequest(ctx, http.MethodPut, endpoint, file)
	if err != nil {
		return nil, err
	}
	req.ContentLength = size
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", contentTypeFor(name))
	req.Header.Set("Accept", "application/json")

	c.logf("PUT %s", endpoint)
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, decodeAPIError(resp)
	}

	var item DriveItem
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&item); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("decode upload response: %w", err)
	}
	if item.Name == "" {
		item.Name = name
	}
	if item.Size == 0 {
		item.Size = size
	}
	return &item, nil
}

type createSessionRequest struct {
	Item struct {
		ConflictBehavior string `json:"@microsoft.graph.conflictBehavior,omitempty"`
	} `json:"item"`
}

func (c *Client) sessionUpload(ctx context.Context, file *os.File, name, endpoint, conflict string, size int64) (*DriveItem, error) {
	var (
		body        io.Reader
		contentType string
	)
	if conflict != "" {
		var request createSessionRequest
		request.Item.ConflictBehavior = conflict
		payload, err := json.Marshal(request)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(payload)
		contentType = "application/json"
	}

	var session struct {
		UploadURL string `json:"uploadUrl"`
	}
	if err := c.doJSON(ctx, http.MethodPost, endpoint, body, contentType, &session); err != nil {
		return nil, err
	}
	if session.UploadURL == "" {
		return nil, fmt.Errorf("Microsoft Graph did not return an upload URL")
	}

	buffer := make([]byte, c.chunkSize())
	for offset := int64(0); offset < size; {
		chunk := len(buffer)
		if remaining := size - offset; remaining < int64(chunk) {
			chunk = int(remaining)
		}

		if _, err := file.Seek(offset, io.SeekStart); err != nil {
			return nil, err
		}
		if _, err := io.ReadFull(file, buffer[:chunk]); err != nil {
			return nil, fmt.Errorf("read %s at offset %d: %w", file.Name(), offset, err)
		}

		req, err := c.newRequest(ctx, http.MethodPut, session.UploadURL, bytes.NewReader(buffer[:chunk]))
		if err != nil {
			return nil, err
		}
		req.ContentLength = int64(chunk)
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", offset, offset+int64(chunk)-1, size))

		c.logf("PUT upload session chunk bytes %d-%d/%d", offset, offset+int64(chunk)-1, size)
		resp, err := c.httpClient().Do(req)
		if err != nil {
			return nil, err
		}

		switch resp.StatusCode {
		case http.StatusOK, http.StatusCreated:
			var item DriveItem
			decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&item)
			resp.Body.Close()
			if decodeErr != nil && !errors.Is(decodeErr, io.EOF) {
				return nil, fmt.Errorf("decode completed upload: %w", decodeErr)
			}
			if item.Name == "" {
				item.Name = name
			}
			if item.Size == 0 {
				item.Size = size
			}
			return &item, nil

		case http.StatusAccepted:
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			offset += int64(chunk)

		default:
			err := decodeAPIError(resp)
			resp.Body.Close()
			return nil, err
		}
	}

	return nil, fmt.Errorf("upload session ended before the file was committed")
}

func (c *Client) itemURL(driveID, folderID, name string) string {
	drive := url.PathEscape(driveID)
	if folderID == "" {
		return c.BaseURL + "/drives/" + drive + "/root:/" + escapePathSegment(name) + ":"
	}
	return c.BaseURL + "/drives/" + drive + "/items/" + url.PathEscape(folderID) + ":/" + escapePathSegment(name) + ":"
}

func escapePathSegment(value string) string {
	return strings.ReplaceAll(url.QueryEscape(value), "+", "%20")
}

func contentTypeFor(name string) string {
	if contentType := mime.TypeByExtension(filepath.Ext(name)); contentType != "" {
		return contentType
	}
	return "application/octet-stream"
}

func validateRemoteName(name string) error {
	if name == "" {
		return fmt.Errorf("remote file name is empty")
	}
	if name == "." || name == ".." {
		return fmt.Errorf("invalid remote file name %q", name)
	}
	if strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("remote file name %q must not contain path separators", name)
	}
	return nil
}
