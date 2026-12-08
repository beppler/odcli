package graph

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func writeTempFile(t *testing.T, name string, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestSimpleUpload(t *testing.T) {
	content := []byte("hello from odcli")
	localPath := writeTempFile(t, "hello.txt", content)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method = %s, want PUT", r.Method)
		}
		wantPath := "/v1.0/drives/drive-1/items/folder-1:/hello.txt:/content"
		if r.URL.Path != wantPath {
			t.Errorf("path = %q, want %q", r.URL.Path, wantPath)
		}
		if got := r.URL.Query().Get("@microsoft.graph.conflictBehavior"); got != "rename" {
			t.Errorf("conflictBehavior = %q, want rename", got)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer secret" {
			t.Errorf("Authorization = %q", got)
		}
		if r.ContentLength != int64(len(content)) {
			t.Errorf("Content-Length = %d, want %d", r.ContentLength, len(content))
		}
		body, _ := io.ReadAll(r.Body)
		if !bytes.Equal(body, content) {
			t.Errorf("body = %q", body)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"item-1","name":"hello.txt","size":%d}`, len(content))
	}))
	defer server.Close()

	client := NewClient(server.URL+"/v1.0", "secret")
	item, err := client.UploadFile(context.Background(), "drive-1", "folder-1", "hello.txt", localPath, "rename")
	if err != nil {
		t.Fatal(err)
	}
	if item.ID != "item-1" || item.Name != "hello.txt" {
		t.Fatalf("unexpected item: %+v", item)
	}
}

func TestSessionUpload(t *testing.T) {
	data := bytes.Repeat([]byte("0123456789abcdef"), 44*1024) // 704 KiB
	localPath := writeTempFile(t, "big.bin", data)

	var (
		mu       sync.Mutex
		received bytes.Buffer
		chunks   int
		server   *httptest.Server
	)

	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/createUploadSession"):
			if r.Method != http.MethodPost {
				t.Errorf("session method = %s, want POST", r.Method)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer secret" {
				t.Errorf("session Authorization = %q", got)
			}
			body, _ := io.ReadAll(r.Body)
			if !strings.Contains(string(body), `"@microsoft.graph.conflictBehavior":"replace"`) {
				t.Errorf("session body = %s", body)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"uploadUrl":%q}`, server.URL+"/upload")
			return

		case r.URL.Path == "/upload":
			if got := r.Header.Get("Authorization"); got != "" {
				t.Errorf("chunk request should not send Authorization, got %q", got)
			}

			var start, end, total int64
			if _, err := fmt.Sscanf(r.Header.Get("Content-Range"), "bytes %d-%d/%d", &start, &end, &total); err != nil {
				t.Errorf("bad Content-Range %q: %v", r.Header.Get("Content-Range"), err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}

			mu.Lock()
			if start != int64(received.Len()) {
				t.Errorf("chunk starts at %d, received %d", start, received.Len())
			}
			chunk, _ := io.ReadAll(r.Body)
			received.Write(chunk)
			chunks++
			mu.Unlock()

			if end+1 < total {
				w.WriteHeader(http.StatusAccepted)
				fmt.Fprint(w, `{"nextExpectedRanges":["..."]}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusCreated)
			fmt.Fprintf(w, `{"id":"item-big","name":"big.bin","size":%d}`, total)
			return
		}

		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer server.Close()

	client := NewClient(server.URL+"/v1.0", "secret")
	client.simpleUploadLimit = 1
	client.uploadChunkSize = 320 * 1024

	item, err := client.UploadFile(context.Background(), "drive-1", "folder-1", "big.bin", localPath, "replace")
	if err != nil {
		t.Fatal(err)
	}
	if item.ID != "item-big" || item.Size != int64(len(data)) {
		t.Fatalf("unexpected item: %+v", item)
	}

	mu.Lock()
	defer mu.Unlock()
	if chunks < 3 {
		t.Fatalf("expected at least 3 chunks, got %d", chunks)
	}
	if !bytes.Equal(received.Bytes(), data) {
		t.Fatalf("received data differs: got %d bytes, want %d", received.Len(), len(data))
	}
}

func TestReplaceFile(t *testing.T) {
	content := []byte("replacement contents")
	localPath := writeTempFile(t, "shared.txt", content)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut {
			t.Errorf("method = %s, want PUT", r.Method)
		}
		wantPath := "/v1.0/drives/drive-1/items/file-1/content"
		if r.URL.Path != wantPath {
			t.Errorf("path = %q, want %q", r.URL.Path, wantPath)
		}
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query %q", r.URL.RawQuery)
		}
		body, _ := io.ReadAll(r.Body)
		if !bytes.Equal(body, content) {
			t.Errorf("body = %q", body)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"id":"file-1","name":"shared.txt","size":%d}`, len(content))
	}))
	defer server.Close()

	client := NewClient(server.URL+"/v1.0", "secret")
	item, err := client.ReplaceFile(context.Background(), "drive-1", "file-1", "shared.txt", localPath)
	if err != nil {
		t.Fatal(err)
	}
	if item.Name != "shared.txt" || item.Size != int64(len(content)) {
		t.Fatalf("unexpected item: %+v", item)
	}
}

func TestReplaceTarget(t *testing.T) {
	file := &DriveItem{
		ID:   "file-1",
		File: &FileFacet{},
		ParentReference: ParentReference{
			DriveID: "drive-1",
		},
	}
	driveID, itemID, err := file.ReplaceTarget()
	if err != nil {
		t.Fatal(err)
	}
	if driveID != "drive-1" || itemID != "file-1" {
		t.Fatalf("got drive=%q item=%q", driveID, itemID)
	}

	remote := &DriveItem{
		RemoteItem: &DriveItem{
			ID:   "remote-file",
			File: &FileFacet{},
			ParentReference: ParentReference{
				DriveID: "remote-drive",
			},
		},
	}
	driveID, itemID, err = remote.ReplaceTarget()
	if err != nil {
		t.Fatal(err)
	}
	if driveID != "remote-drive" || itemID != "remote-file" {
		t.Fatalf("got drive=%q item=%q", driveID, itemID)
	}
}

func TestUploadValidatesName(t *testing.T) {
	client := NewClient("https://example.com", "secret")
	if _, err := client.UploadFile(context.Background(), "d", "f", "../evil", "x", "replace"); err == nil {
		t.Fatal("expected an error for a name containing path separators")
	}
	if _, err := client.UploadFile(context.Background(), "d", "f", "", "x", "replace"); err == nil {
		t.Fatal("expected an error for an empty name")
	}
}

func TestUploadRejectsDirectory(t *testing.T) {
	client := NewClient("https://example.com", "secret")
	if _, err := client.UploadFile(context.Background(), "d", "f", "x", t.TempDir(), "replace"); err == nil {
		t.Fatal("expected an error for a directory")
	}
}
