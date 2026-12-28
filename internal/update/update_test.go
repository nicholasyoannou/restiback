package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
)

func TestCheckAndDownload(t *testing.T) {
	setup := []byte("the setup file")
	sum := sha256.Sum256(setup)
	good := "sha256:" + hex.EncodeToString(sum[:])
	var body string
	status := http.StatusOK
	served := setup
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/repos/me/restiback/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	})
	mux.HandleFunc("/me/restiback/releases/download/", func(w http.ResponseWriter, _ *http.Request) { w.Write(served) })
	api, pages, Repository = server.URL, server.URL, "me/restiback"
	defer func() { Repository = "" }()
	t.Setenv("RESTIBACK_HOME", t.TempDir())

	release := func(tag, file, url, digest string) string {
		return fmt.Sprintf(`{"tag_name":%q,"html_url":"%s/me/restiback/releases/tag/%s","body":"New things","assets":[{"name":%q,"browser_download_url":%q,"digest":%q}]}`,
			tag, server.URL, tag, file, url, digest)
	}
	url := server.URL + "/me/restiback/releases/download/v0.10.0/Restiback-0.10.0-setup.exe"
	for _, c := range []struct {
		name, body string
		status     int
		found, bad bool
	}{
		{"newer, by number and not by letter", release("v0.10.0", "Restiback-0.10.0-setup.exe", url, good), 200, true, false},
		{"same version", release("v0.9.0", "Restiback-0.9.0-setup.exe", url, good), 200, false, false},
		{"older version", release("v0.8.0", "Restiback-0.8.0-setup.exe", url, good), 200, false, false},
		{"setup file not uploaded yet", release("v0.10.0", "notes.txt", url, good), 200, false, false},
		{"nothing released", `{}`, 404, false, false},
		{"tag that is no version", release("latest", "x", url, good), 200, false, false},
		{"no checksum", release("v0.10.0", "Restiback-0.10.0-setup.exe", url, ""), 200, false, true},
		{"file on another site", release("v0.10.0", "Restiback-0.10.0-setup.exe", "https://evil.example/x.exe", good), 200, false, true},
		{"file of another project", release("v0.10.0", "Restiback-0.10.0-setup.exe", server.URL+"/me/restiback-evil/releases/download/x", good), 200, false, true},
		{"GitHub is down", ``, 500, false, true},
	} {
		body, status = c.body, c.status
		r, err := Check(context.Background(), "0.9.0")
		if (r != nil) != c.found || (err != nil) != c.bad {
			t.Errorf("%s: release %v, error %v", c.name, r, err)
		}
	}

	body, status = release("v0.10.0", "Restiback-0.10.0-setup.exe", url, good), 200
	r, err := Check(context.Background(), "0.9.0")
	if err != nil {
		t.Fatal(err)
	}
	file, err := Download(context.Background(), *r)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(file); string(b) != string(setup) {
		t.Error("the setup file was not saved")
	}
	Clean()
	served = []byte("something else")
	if _, err := Download(context.Background(), *r); err == nil {
		t.Error("a file with another checksum must be refused")
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("a refused file must not stay on the disk")
	}

	Repository = ""
	if r, err := Check(context.Background(), "0.0.1"); r != nil || err != nil {
		t.Error("a copy built by hand must never check")
	}
}
