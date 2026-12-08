package graph

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestResolveShare(t *testing.T) {
	shareURL := "https://1drv.ms/u/s!Example"
	token, err := ShareToken(shareURL)
	if err != nil {
		t.Fatal(err)
	}

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %s, want GET", r.Method)
		}
		if r.URL.Path != "/v1.0/shares/"+token+"/driveItem" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"item-1","name":"report.pdf","size":42,"file":{"mimeType":"application/pdf"}}`)
	}))
	defer server.Close()

	client := NewClient(server.URL+"/v1.0", "secret")
	item, err := client.ResolveShare(context.Background(), shareURL)
	if err != nil {
		t.Fatal(err)
	}
	if item.ID != "item-1" || item.DisplayName() != "report.pdf" {
		t.Fatalf("unexpected item: %+v", item)
	}
	if !item.IsFile() || item.IsFolder() {
		t.Fatalf("expected a file, got %+v", item)
	}
}

func TestResolveShareError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"code":"unauthenticated","message":"The caller is not authenticated."}}`)
	}))
	defer server.Close()

	client := NewClient(server.URL, "secret")
	_, err := client.ResolveShare(context.Background(), "https://1drv.ms/x")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "unauthenticated") {
		t.Fatalf("error = %v", err)
	}
}

func TestDownloadFromDownloadURL(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "" {
			t.Errorf("download URL request should not send Authorization, got %q", got)
		}
		fmt.Fprint(w, "file contents")
	}))
	defer server.Close()

	item := &DriveItem{
		Name:        "hello.txt",
		File:        &FileFacet{},
		DownloadURL: server.URL + "/download",
	}
	client := NewClient(server.URL, "secret")

	var buf bytes.Buffer
	n, err := client.Download(context.Background(), "https://1drv.ms/x", item, &buf)
	if err != nil {
		t.Fatal(err)
	}
	if n != int64(len("file contents")) || buf.String() != "file contents" {
		t.Fatalf("downloaded %d bytes: %q", n, buf.String())
	}
}

func TestDownloadFallsBackToContentEndpoint(t *testing.T) {
	shareURL := "https://1drv.ms/u/s!Fallback"
	token, err := ShareToken(shareURL)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/shares/"+token+"/driveItem/content" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		fmt.Fprint(w, "fallback contents")
	}))
	defer server.Close()

	client := NewClient(server.URL, "secret")
	item := &DriveItem{Name: "file.bin", File: &FileFacet{}}

	var buf bytes.Buffer
	if _, err := client.Download(context.Background(), shareURL, item, &buf); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "fallback contents" {
		t.Fatalf("body = %q", buf.String())
	}
}

func TestDownloadFolderFails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("unexpected HTTP request")
	}))
	defer server.Close()

	client := NewClient(server.URL, "secret")
	item := &DriveItem{Name: "folder", Folder: &FolderFacet{}}
	if _, err := client.Download(context.Background(), "https://1drv.ms/x", item, &bytes.Buffer{}); err == nil {
		t.Fatal("expected an error for a folder")
	}
}

func TestUploadFolder(t *testing.T) {
	folder := &DriveItem{
		ID:     "folder-1",
		Name:   "Shared",
		Folder: &FolderFacet{},
		ParentReference: ParentReference{
			DriveID: "drive-1",
		},
	}
	driveID, folderID, err := folder.UploadFolder()
	if err != nil {
		t.Fatal(err)
	}
	if driveID != "drive-1" || folderID != "folder-1" {
		t.Fatalf("got drive=%q folder=%q", driveID, folderID)
	}

	file := &DriveItem{
		ID:   "file-1",
		Name: "shared.txt",
		File: &FileFacet{},
		ParentReference: ParentReference{
			DriveID: "drive-2",
			ID:      "parent-folder",
		},
	}
	driveID, folderID, err = file.UploadFolder()
	if err != nil {
		t.Fatal(err)
	}
	if driveID != "drive-2" || folderID != "parent-folder" {
		t.Fatalf("got drive=%q folder=%q", driveID, folderID)
	}
}

func TestRemoteItemUploadFolder(t *testing.T) {
	item := &DriveItem{
		RemoteItem: &DriveItem{
			ID:     "remote-folder",
			Name:   "Remote",
			Folder: &FolderFacet{},
			ParentReference: ParentReference{
				DriveID: "remote-drive",
			},
		},
	}
	driveID, folderID, err := item.UploadFolder()
	if err != nil {
		t.Fatal(err)
	}
	if driveID != "remote-drive" || folderID != "remote-folder" {
		t.Fatalf("got drive=%q folder=%q", driveID, folderID)
	}
}

func TestAPIErrorIncludesGraphMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"error": map[string]string{
				"code":    "accessDenied",
				"message": "You do not have access.",
			},
		})
	}))
	defer server.Close()

	client := NewClient(server.URL, "secret")
	err := client.doJSON(context.Background(), http.MethodGet, server.URL, nil, "", nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	apiErr, ok := err.(*APIError)
	if !ok {
		t.Fatalf("error type = %T, want *APIError", err)
	}
	if apiErr.Code != "accessDenied" || apiErr.Message != "You do not have access." {
		t.Fatalf("unexpected error: %+v", apiErr)
	}
}

func TestItemURLUsesGraphPathSyntax(t *testing.T) {
	client := NewClient("https://graph.example/v1.0", "token")
	got := client.itemURL("drive id", "folder/id", "hello world.txt")
	want := "https://graph.example/v1.0/drives/drive%20id/items/folder%2Fid:/hello%20world.txt:"
	if got != want {
		t.Fatalf("itemURL() = %q, want %q", got, want)
	}
}

func TestShareTokenIsEscapedInPath(t *testing.T) {
	token, err := ShareToken("https://example.com/a?b=c")
	if err != nil {
		t.Fatal(err)
	}
	if escaped := url.PathEscape(token); strings.ContainsAny(escaped, "?&=") {
		t.Fatalf("token was not escaped: %q", escaped)
	}
}
