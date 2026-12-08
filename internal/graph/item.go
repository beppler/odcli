package graph

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// DriveItem is the subset of a Microsoft Graph driveItem used by odcli.
type DriveItem struct {
	ID              string          `json:"id"`
	Name            string          `json:"name"`
	Size            int64           `json:"size"`
	File            *FileFacet      `json:"file"`
	Folder          *FolderFacet    `json:"folder"`
	DownloadURL     string          `json:"@microsoft.graph.downloadUrl"`
	ParentReference ParentReference `json:"parentReference"`
	RemoteItem      *DriveItem      `json:"remoteItem"`
}

// FileFacet contains file-specific metadata.
type FileFacet struct {
	MimeType string `json:"mimeType"`
}

// FolderFacet contains folder-specific metadata.
type FolderFacet struct {
	ChildCount int `json:"childCount"`
}

// ParentReference identifies the drive and parent item of a drive item.
type ParentReference struct {
	DriveID string `json:"driveId"`
	ID      string `json:"id"`
	Path    string `json:"path"`
}

// IsFolder reports whether the item is a folder.
func (d *DriveItem) IsFolder() bool {
	return d.Folder != nil || (d.RemoteItem != nil && d.RemoteItem.Folder != nil)
}

// IsFile reports whether the item is a file.
func (d *DriveItem) IsFile() bool {
	return d.File != nil || (d.RemoteItem != nil && d.RemoteItem.File != nil)
}

// DisplayName returns the item's name, accounting for remote items.
func (d *DriveItem) DisplayName() string {
	if d.Name != "" {
		return d.Name
	}
	if d.RemoteItem != nil {
		return d.RemoteItem.Name
	}
	return ""
}

func (d *DriveItem) downloadLink() string {
	if d.DownloadURL != "" {
		return d.DownloadURL
	}
	if d.RemoteItem != nil {
		return d.RemoteItem.DownloadURL
	}
	return ""
}

// UploadFolder returns the drive and folder into which an upload should go.
// If the sharing link points to a file, the upload is placed in that file's
// parent folder.
func (d *DriveItem) UploadFolder() (driveID, folderID string, err error) {
	items := []*DriveItem{d}
	if d.RemoteItem != nil {
		items = append(items, d.RemoteItem)
	}

	// Graph may put the useful fields on the outer item, on remoteItem, or
	// split them between the two, so consider both.
	fallbackDriveID := ""
	fallbackFolderID := ""
	for _, item := range items {
		fallbackDriveID = firstNonEmpty(fallbackDriveID, item.ParentReference.DriveID)
		fallbackFolderID = firstNonEmpty(fallbackFolderID, item.ParentReference.ID)
	}

	for _, item := range items {
		if item.Folder != nil && item.ID != "" {
			if drive := firstNonEmpty(item.ParentReference.DriveID, fallbackDriveID); drive != "" {
				return drive, item.ID, nil
			}
		}
	}
	for _, item := range items {
		if item.File != nil {
			if drive := firstNonEmpty(item.ParentReference.DriveID, fallbackDriveID); drive != "" {
				return drive, firstNonEmpty(item.ParentReference.ID, fallbackFolderID), nil
			}
		}
	}

	if fallbackDriveID == "" {
		return "", "", fmt.Errorf("sharing link does not include a drive identifier")
	}
	return "", "", fmt.Errorf("sharing link does not point to a file or folder")
}

// ReplaceTarget returns the drive and item ID to use when replacing the
// contents of a shared file.
func (d *DriveItem) ReplaceTarget() (driveID, itemID string, err error) {
	items := []*DriveItem{d}
	if d.RemoteItem != nil {
		items = append(items, d.RemoteItem)
	}

	fallbackDriveID := ""
	for _, item := range items {
		fallbackDriveID = firstNonEmpty(fallbackDriveID, item.ParentReference.DriveID)
	}
	for _, item := range items {
		if item.File != nil && item.ID != "" {
			if drive := firstNonEmpty(item.ParentReference.DriveID, fallbackDriveID); drive != "" {
				return drive, item.ID, nil
			}
		}
	}

	return "", "", fmt.Errorf("sharing link does not point to a file")
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// ShareToken converts a OneDrive sharing URL into a Microsoft Graph sharing
// token ("u!" followed by unpadded base64url-encoded URL). A value that is
// already a sharing token is returned unchanged.
func ShareToken(shareURL string) (string, error) {
	shareURL = strings.TrimSpace(shareURL)
	if shareURL == "" {
		return "", fmt.Errorf("sharing URL is empty")
	}
	if strings.HasPrefix(shareURL, "u!") {
		return shareURL, nil
	}

	u, err := url.Parse(shareURL)
	if err != nil {
		return "", fmt.Errorf("invalid sharing URL: %w", err)
	}
	if !strings.EqualFold(u.Scheme, "https") && !strings.EqualFold(u.Scheme, "http") {
		return "", fmt.Errorf("invalid sharing URL: expected an http or https URL")
	}
	if u.Host == "" {
		return "", fmt.Errorf("invalid sharing URL: missing host")
	}

	return "u!" + base64.RawURLEncoding.EncodeToString([]byte(shareURL)), nil
}

// ResolveShare returns the driveItem behind a sharing URL.
func (c *Client) ResolveShare(ctx context.Context, shareURL string) (*DriveItem, error) {
	token, err := ShareToken(shareURL)
	if err != nil {
		return nil, err
	}

	endpoint := c.BaseURL + "/shares/" + url.PathEscape(token) + "/driveItem"
	var item DriveItem
	if err := c.doJSON(ctx, http.MethodGet, endpoint, nil, "", &item); err != nil {
		return nil, fmt.Errorf("resolve sharing link: %w", err)
	}
	if item.ID == "" && item.RemoteItem == nil {
		return nil, fmt.Errorf("sharing link did not resolve to a drive item")
	}
	return &item, nil
}
