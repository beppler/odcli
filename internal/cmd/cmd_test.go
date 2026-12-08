package cmd

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.beppler.dev.br/odcli/internal/graph"
)

func runCommand(t *testing.T, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	root := newRootCmd()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err = root.Execute()
	return out.String(), errOut.String(), err
}

func TestDownloadCommand(t *testing.T) {
	shareURL := "https://1drv.ms/u/s!DownloadCommand"
	shareToken, err := graph.ShareToken(shareURL)
	if err != nil {
		t.Fatal(err)
	}

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/shares/" + shareToken + "/driveItem":
			if got := r.Header.Get("Authorization"); got != "Bearer secret" {
				t.Errorf("Authorization = %q", got)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"item-1","name":"remote.txt","size":5,"file":{},"@microsoft.graph.downloadUrl":%q}`, server.URL+"/content")
		case "/content":
			if got := r.Header.Get("Authorization"); got != "" {
				t.Errorf("content request should not send Authorization, got %q", got)
			}
			fmt.Fprint(w, "hello")
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	outputPath := filepath.Join(t.TempDir(), "downloaded.txt")
	_, stderr, err := runCommand(t,
		"download", shareURL,
		"--output", outputPath,
		"--token", "secret",
		"--graph-url", server.URL+"/v1.0",
	)
	if err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "hello" {
		t.Fatalf("downloaded %q, want hello", data)
	}
	if !strings.Contains(stderr, "Downloaded remote.txt") {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestDownloadSanitizesRemoteName(t *testing.T) {
	shareURL := "https://1drv.ms/u/s!DownloadNameTest"
	shareToken, err := graph.ShareToken(shareURL)
	if err != nil {
		t.Fatal(err)
	}

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1.0/shares/" + shareToken + "/driveItem":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"item-1","name":"../evil.txt","size":5,"file":{},"@microsoft.graph.downloadUrl":%q}`, server.URL+"/content")
		case "/content":
			fmt.Fprint(w, "hello")
		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer server.Close()

	outputDir := t.TempDir()
	_, _, err = runCommand(t,
		"download", shareURL,
		"--output", outputDir,
		"--token", "secret",
		"--graph-url", server.URL+"/v1.0",
	)
	if err != nil {
		t.Fatal(err)
	}

	downloaded := filepath.Join(outputDir, "evil.txt")
	if data, err := os.ReadFile(downloaded); err != nil || string(data) != "hello" {
		t.Fatalf("expected %s to contain the download (data=%q, err=%v)", downloaded, data, err)
	}
}

func TestUploadCommandReplacesSharedFile(t *testing.T) {
	shareURL := "https://1drv.ms/u/s!UploadFileCommand"
	shareToken, err := graph.ShareToken(shareURL)
	if err != nil {
		t.Fatal(err)
	}

	localPath := filepath.Join(t.TempDir(), "replacement.txt")
	if err := os.WriteFile(localPath, []byte("new contents"), 0o600); err != nil {
		t.Fatal(err)
	}

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1.0/shares/"+shareToken+"/driveItem":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"file-1","name":"shared.txt","file":{},"parentReference":{"driveId":"drive-1"}}`)

		case r.URL.Path == "/v1.0/drives/drive-1/items/file-1/content":
			body, _ := io.ReadAll(r.Body)
			if string(body) != "new contents" {
				t.Errorf("body = %q", body)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"file-1","name":"shared.txt","size":%d}`, len(body))

		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	_, stderr, err := runCommand(t,
		"upload", shareURL, localPath,
		"--token", "secret",
		"--graph-url", server.URL+"/v1.0",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "Uploaded shared.txt") {
		t.Fatalf("stderr = %q", stderr)
	}
}

func TestUploadCommandRejectsNameForFileLink(t *testing.T) {
	shareURL := "https://1drv.ms/u/s!UploadNameTest"
	shareToken, err := graph.ShareToken(shareURL)
	if err != nil {
		t.Fatal(err)
	}

	localPath := filepath.Join(t.TempDir(), "replacement.txt")
	if err := os.WriteFile(localPath, []byte("new contents"), 0o600); err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1.0/shares/"+shareToken+"/driveItem" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"file-1","name":"shared.txt","file":{},"parentReference":{"driveId":"drive-1"}}`)
	}))
	defer server.Close()

	_, _, err = runCommand(t,
		"upload", shareURL, localPath,
		"--name", "other.txt",
		"--token", "secret",
		"--graph-url", server.URL+"/v1.0",
	)
	if err == nil || !strings.Contains(err.Error(), "--name cannot be used") {
		t.Fatalf("error = %v", err)
	}
}

func TestUploadCommand(t *testing.T) {
	shareURL := "https://1drv.ms/f/s!UploadCommand"
	shareToken, err := graph.ShareToken(shareURL)
	if err != nil {
		t.Fatal(err)
	}

	localPath := filepath.Join(t.TempDir(), "local.txt")
	if err := os.WriteFile(localPath, []byte("upload body"), 0o600); err != nil {
		t.Fatal(err)
	}

	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v1.0/shares/"+shareToken+"/driveItem":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"id":"folder-1","name":"Shared","folder":{},"parentReference":{"driveId":"drive-1"}}`)

		case r.URL.Path == "/v1.0/drives/drive-1/items/folder-1:/renamed.txt:/content":
			if got := r.URL.Query().Get("@microsoft.graph.conflictBehavior"); got != "rename" {
				t.Errorf("conflictBehavior = %q", got)
			}
			body, _ := io.ReadAll(r.Body)
			if string(body) != "upload body" {
				t.Errorf("body = %q", body)
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"id":"item-2","name":"renamed.txt","size":%d}`, len(body))

		default:
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()

	_, stderr, err := runCommand(t,
		"upload", shareURL, localPath,
		"--name", "renamed.txt",
		"--if-exists", "rename",
		"--token", "secret",
		"--graph-url", server.URL+"/v1.0",
	)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stderr, "Uploaded renamed.txt") {
		t.Fatalf("stderr = %q", stderr)
	}
}
