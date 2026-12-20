package sync

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	stdsync "sync"
	"testing"
	"time"

	"gal-launcher-v2/internal/launcher"
)

func TestLocalFolderSyncRoundTripAndZipSlipDefense(t *testing.T) {
	tmp := t.TempDir()
	userA := filepath.Join(tmp, "pcA")
	userB := filepath.Join(tmp, "pcB")
	syncDir := filepath.Join(tmp, "cloud-sync")
	saveDir := filepath.Join(tmp, "saves", "game1")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "slot.sav"), []byte("hello-cloud"), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := launcher.CreateSaveBackupWithOptions(userA, "game-1", []string{saveDir}, launcher.SaveBackupOptions{
		Reason: "manual",
		Pinned: true,
		Note:   "cloud save",
	}, time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}

	backend, err := NewLocalFolderBackend(syncDir)
	if err != nil {
		t.Fatal(err)
	}
	if err := backend.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection failed: %v", err)
	}

	pushRes, err := SyncGameBackups(context.Background(), backend, userA, "game-1", "push")
	if err != nil {
		t.Fatalf("push failed: %v", err)
	}
	if pushRes.Uploaded != 1 {
		t.Fatalf("expected 1 uploaded, got %+v", pushRes)
	}

	pullRes, err := SyncGameBackups(context.Background(), backend, userB, "game-1", "pull")
	if err != nil {
		t.Fatalf("pull failed: %v", err)
	}
	if pullRes.Downloaded != 1 || len(pullRes.Backups) != 1 || !pullRes.Backups[0].Pinned || pullRes.Backups[0].Note != "cloud save" {
		t.Fatalf("unexpected pull result: %+v", pullRes)
	}
	gotBytes, err := os.ReadFile(filepath.Join(pullRes.Backups[0].Directory, "0", "slot.sav"))
	if err != nil || string(gotBytes) != "hello-cloud" {
		t.Fatalf("expected pulled file content hello-cloud, got %q err=%v", string(gotBytes), err)
	}

	// Verify Zip Slip attack payload is rejected.
	var evilBuf bytes.Buffer
	zw := zip.NewWriter(&evilBuf)
	w, _ := zw.Create("../../evil.txt")
	_, _ = w.Write([]byte("pwn"))
	_ = zw.Close()

	if _, err := UnpackSaveBackupZip(evilBuf.Bytes(), filepath.Join(tmp, "unpack-target", b.ID)); err == nil {
		t.Fatalf("expected Zip Slip traversal to be rejected")
	}
	if _, err := os.Stat(filepath.Join(tmp, "evil.txt")); !os.IsNotExist(err) {
		t.Fatalf("Zip Slip wrote outside destination!")
	}
}

func TestWebDAVBackendTrailingSlashAndMkcol405(t *testing.T) {
	var mu stdsync.Mutex
	files := map[string][]byte{}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		if !ok || user != "alice" || pass != "app-secret" {
			w.Header().Set("WWW-Authenticate", `Basic realm="dav"`)
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		rel := path.Clean("/" + r.URL.Path)
		switch r.Method {
		case "MKCOL":
			// Simulate Nutstore returning 405 Method Not Allowed on existing/parent dirs.
			w.WriteHeader(http.StatusMethodNotAllowed)
		case "PROPFIND":
			w.Header().Set("Content-Type", "application/xml; charset=utf-8")
			w.WriteHeader(http.StatusMultiStatus)
			mu.Lock()
			var items string
			for k, data := range files {
				if path.Dir(k) == path.Clean("/dav"+r.URL.Path) || r.URL.Path == "/dav/" || path.Dir(k) == rel {
					_ = data
					items += `<D:response><D:href>` + k + `</D:href><D:propstat><D:prop><D:displayname>` + path.Base(k) + `</D:displayname><D:getcontentlength>4</D:getcontentlength></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>`
				}
			}
			mu.Unlock()
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><D:multistatus xmlns:D="DAV:"><D:response><D:href>` + r.URL.Path + `</D:href><D:propstat><D:prop><D:resourcetype><D:collection/></D:resourcetype></D:prop><D:status>HTTP/1.1 200 OK</D:status></D:propstat></D:response>` + items + `</D:multistatus>`))
		case "PUT":
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			files[rel] = body
			mu.Unlock()
			w.WriteHeader(http.StatusCreated)
		case "GET":
			mu.Lock()
			data, exists := files[rel]
			mu.Unlock()
			if !exists {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case "DELETE":
			mu.Lock()
			delete(files, rel)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	// Intentionally omit trailing slash in input URL.
	backend, err := NewWebDAVBackend(srv.URL+"/dav", "alice", "app-secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	if backend.rootURL != srv.URL+"/dav/" {
		t.Fatalf("expected trailing slash on rootURL, got %q", backend.rootURL)
	}
	if err := backend.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection failed: %v", err)
	}
	if err := backend.Upload(context.Background(), "games/g1/test.zip", []byte("zip!")); err != nil {
		t.Fatalf("Upload failed despite MKCOL 405 tolerance: %v", err)
	}
	got, err := backend.Download(context.Background(), "games/g1/test.zip")
	if err != nil || string(got) != "zip!" {
		t.Fatalf("Download failed: got=%q err=%v", string(got), err)
	}
	objs, err := backend.List(context.Background(), "games/g1")
	if err != nil || len(objs) != 1 || objs[0].Name != "test.zip" {
		t.Fatalf("List failed: objs=%+v err=%v", objs, err)
	}
	if err := backend.Delete(context.Background(), "games/g1/test.zip"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
}

func TestPullRejectsManifestIDMismatchAndCleansUp(t *testing.T) {
	tmp := t.TempDir()
	userSrc := filepath.Join(tmp, "srcUser")
	userDst := filepath.Join(tmp, "dstUser")
	syncDir := filepath.Join(tmp, "cloud")
	saveDir := filepath.Join(tmp, "saves")
	if err := os.MkdirAll(saveDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(saveDir, "slot.sav"), []byte("payload"), 0o644); err != nil {
		t.Fatal(err)
	}

	b, err := launcher.CreateSaveBackupWithOptions(userSrc, "g1", []string{saveDir}, launcher.SaveBackupOptions{Reason: "manual"}, time.Date(2026, 11, 2, 8, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	zipBytes, err := PackSaveBackupZip(b)
	if err != nil {
		t.Fatal(err)
	}

	backend, err := NewLocalFolderBackend(syncDir)
	if err != nil {
		t.Fatal(err)
	}
	// Upload under a mismatched remote filename!
	if err := backend.Upload(context.Background(), "games/g1/mismatched-name.zip", zipBytes); err != nil {
		t.Fatal(err)
	}

	if _, err := SyncGameBackups(context.Background(), backend, userDst, "g1", "pull"); err == nil {
		t.Fatalf("expected error when remote filename mismatches manifest.ID")
	}
	root, _ := launcher.SaveBackupRoot(userDst, "g1")
	if _, statErr := os.Stat(filepath.Join(root, "mismatched-name")); !os.IsNotExist(statErr) {
		t.Fatalf("expected mismatched unpack directory to be cleaned up, err=%v", statErr)
	}
}
