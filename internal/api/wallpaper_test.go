package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Achno/gowall/config"
	request "github.com/Achno/gowall/pkg/requests"
)

func TestGetWallpaperOfTheDay(t *testing.T) {
	const imageURL = "https://w.wallhaven.cc/full/ab/wallhaven-abc123.jpg"
	const secondURL = "https://w.wallhaven.cc/full/de/wallhaven-def456.png"

	tests := []struct {
		name string
		body string
		want string
	}{
		{
			name: "single result uses full resolution path",
			body: fmt.Sprintf(`{"data":[{"path":%q,"purity":"sfw","thumbs":{"large":"https://th.wallhaven.cc/thumbnail.jpg"}}]}`, imageURL),
			want: imageURL,
		},
		{
			name: "preserves ranking",
			body: fmt.Sprintf(`{"data":[{"path":%q,"purity":"sfw"},{"path":%q,"purity":"sfw"}]}`, imageURL, secondURL),
			want: imageURL,
		},
		{
			name: "skips unsafe and unusable results",
			body: fmt.Sprintf(`{"data":[
				{"path":%q,"purity":"nsfw"},
				{"path":%q,"purity":"sketchy"},
				{"path":"","purity":"sfw"},
				{"path":"https://example.com/image.jpg","purity":"sfw"},
				{"path":%q,"purity":"sfw"}]}`, imageURL, imageURL, secondURL),
			want: secondURL,
		},
		{name: "empty results", body: `{"data":[]}`},
		{name: "missing results", body: `{}`},
		{name: "empty response", body: ``},
		{name: "null response", body: `null`},
		{name: "malformed json", body: `{`},
		{name: "login page", body: `<html><title>Log in</title></html>`},
		{name: "invalid result type", body: `{"data":"invalid"}`},
		{name: "missing purity", body: fmt.Sprintf(`{"data":[{"path":%q}]}`, imageURL)},
		{name: "non https url", body: `{"data":[{"path":"http://w.wallhaven.cc/full/ab/image.jpg","purity":"sfw"}]}`},
		{name: "relative url", body: `{"data":[{"path":"/full/ab/image.jpg","purity":"sfw"}]}`},
		{name: "invalid url", body: `{"data":[{"path":"https://w.wallhaven.cc/full/%zz.jpg","purity":"sfw"}]}`},
		{name: "unexpected host", body: `{"data":[{"path":"https://w.wallhaven.cc.example.com/full/ab/image.jpg","purity":"sfw"}]}`},
		{name: "credentials in url", body: `{"data":[{"path":"https://user@w.wallhaven.cc/full/ab/image.jpg","purity":"sfw"}]}`},
		{name: "thumbnail path", body: `{"data":[{"path":"https://w.wallhaven.cc/thumbs/image.jpg","purity":"sfw"}]}`},
		{name: "unsupported extension", body: `{"data":[{"path":"https://w.wallhaven.cc/full/ab/image.html","purity":"sfw"}]}`},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v1/search" {
					t.Errorf("unexpected request: %s %s", r.Method, r.URL)
				}
				wantQuery := map[string]string{
					"sorting": "toplist", "topRange": "1d", "order": "desc",
					"purity": "100", "atleast": "1920x1080",
				}
				query := r.URL.Query()
				if len(query) != len(wantQuery) {
					t.Errorf("unexpected query parameters: %v", query)
				}
				for key, want := range wantQuery {
					if got := query.Get(key); got != want {
						t.Errorf("query %s = %q, want %q", key, got, want)
					}
				}
				if got := r.Header.Get("User-Agent"); got != "gowall/"+config.Version {
					t.Errorf("unexpected user agent: %q", got)
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, tt.body)
			}))
			defer server.Close()

			got, err := getWallpaperOfTheDay(request.NewURLClient(time.Second), server.URL+"/api/v1/search")
			if tt.want == "" {
				if err == nil || got != "" {
					t.Fatalf("got (%q, %v), want an error and no URL", got, err)
				}
				if !strings.Contains(err.Error(), "wallhaven:") {
					t.Errorf("error does not identify the source: %v", err)
				}
				return
			}
			if err != nil || got != tt.want {
				t.Fatalf("got (%q, %v), want (%q, nil)", got, err, tt.want)
			}
		})
	}
}

func TestGetWallpaperOfTheDayHTTPError(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests, http.StatusInternalServerError} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "upstream failure", status)
			}))
			defer server.Close()

			got, err := getWallpaperOfTheDay(request.NewURLClient(time.Second), server.URL)
			if got != "" || err == nil {
				t.Fatalf("got (%q, %v), want an error and no URL", got, err)
			}
			var statusErr *request.StatusError
			if !errors.As(err, &statusErr) || statusErr.Code != status {
				t.Fatalf("error does not preserve HTTP status %d: %v", status, err)
			}
			if !strings.Contains(err.Error(), http.StatusText(status)) {
				t.Errorf("missing HTTP status description: %v", err)
			}
		})
	}
}

func TestGetWallpaperOfTheDayTimeout(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()

	got, err := getWallpaperOfTheDay(request.NewURLClient(100*time.Millisecond), server.URL)
	if got != "" || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got (%q, %v), want a timeout and no URL", got, err)
	}
}
