package imageio

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Achno/gowall/config"
)

func wallpaperOutputDir(t *testing.T) string {
	t.Helper()
	previous := config.GowallConfig.OutputFolder
	dir := t.TempDir()
	config.GowallConfig.OutputFolder = dir
	t.Cleanup(func() { config.GowallConfig.OutputFolder = previous })
	return dir
}

func TestSaveUrlAsImg(t *testing.T) {
	for _, format := range []string{"jpg", "png"} {
		t.Run(format, func(t *testing.T) {
			dir := wallpaperOutputDir(t)
			var encoded bytes.Buffer
			img := image.NewRGBA(image.Rect(0, 0, 2, 2))
			var err error
			if format == "jpg" {
				err = jpeg.Encode(&encoded, img, nil)
			} else {
				err = png.Encode(&encoded, img)
			}
			if err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Query().Get("test") != "1" {
					t.Error("image URL query was lost")
				}
				contentType := "image/jpeg"
				if format == "png" {
					contentType = "image/png"
				}
				w.Header().Set("Content-Type", contentType)
				w.Write(encoded.Bytes())
			}))
			defer server.Close()

			path, err := SaveUrlAsImg(server.URL + "/image." + format + "?test=1")
			if err != nil {
				t.Fatal(err)
			}
			if filepath.Dir(path) != dir || filepath.Ext(path) != "."+format ||
				!strings.HasPrefix(filepath.Base(path), "wall-") {
				t.Errorf("unexpected output path: %s", path)
			}
			saved, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(saved, encoded.Bytes()) {
				t.Error("downloaded image differs from the original")
			}
			if _, _, err := image.DecodeConfig(bytes.NewReader(saved)); err != nil {
				t.Errorf("saved file is not a decodable image: %v", err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 {
				t.Errorf("expected only the completed image, got %v (error: %v)", entries, err)
			}
		})
	}
}

func TestSaveUrlAsImgFailureLeavesNoFiles(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		contentType string
		truncated   bool
	}{
		{name: "not found", status: http.StatusNotFound, contentType: "image/jpeg"},
		{name: "rate limited", status: http.StatusTooManyRequests, contentType: "text/plain"},
		{name: "login page", status: http.StatusOK, contentType: "text/html"},
		{name: "invalid content type", status: http.StatusOK, contentType: "invalid; type;"},
		{name: "truncated download", status: http.StatusOK, contentType: "image/jpeg", truncated: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := wallpaperOutputDir(t)
			existing := filepath.Join(dir, "existing.jpg")
			if err := os.WriteFile(existing, []byte("keep me"), 0644); err != nil {
				t.Fatal(err)
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tt.contentType)
				if tt.truncated {
					w.Header().Set("Content-Length", "1000")
				}
				w.WriteHeader(tt.status)
				w.Write([]byte("incomplete"))
			}))
			defer server.Close()

			path, err := SaveUrlAsImg(server.URL + "/image.jpg")
			if err == nil || path != "" {
				t.Fatalf("got (%q, %v), want an error and no path", path, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 || entries[0].Name() != "existing.jpg" {
				t.Fatalf("failed download changed output directory: %v (error: %v)", entries, err)
			}
			saved, err := os.ReadFile(existing)
			if err != nil || string(saved) != "keep me" {
				t.Errorf("existing image was changed: %q (error: %v)", saved, err)
			}
		})
	}
}

func TestSaveUrlAsImgTimeout(t *testing.T) {
	for _, duringBody := range []bool{false, true} {
		name := "before response"
		if duringBody {
			name = "during download"
		}
		t.Run(name, func(t *testing.T) {
			dir := wallpaperOutputDir(t)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if duringBody {
					w.Header().Set("Content-Type", "image/jpeg")
					w.Write([]byte("incomplete"))
					w.(http.Flusher).Flush()
				}
				<-r.Context().Done()
			}))
			defer server.Close()

			path, err := saveURLAsImg(server.URL+"/image.jpg", &http.Client{Timeout: 100 * time.Millisecond})
			if path != "" || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("got (%q, %v), want a timeout and no path", path, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Errorf("timeout left files behind: %v (error: %v)", entries, err)
			}
		})
	}
}

func TestSaveUrlAsImgRejectsInvalidURL(t *testing.T) {
	for _, url := range []string{"https://example.com/%zz.jpg", "https://example.com/image.html", "https://example.com/"} {
		t.Run(url, func(t *testing.T) {
			dir := wallpaperOutputDir(t)
			path, err := SaveUrlAsImg(url)
			if path != "" || err == nil {
				t.Fatalf("got (%q, %v), want an error and no path", path, err)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 0 {
				t.Errorf("invalid URL left files behind: %v (error: %v)", entries, err)
			}
		})
	}
}
