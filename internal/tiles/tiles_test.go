package tiles

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

const png = "\x89PNG\r\n\x1a\nresto"

func get(h http.Handler, path string) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w
}

func TestCachesAndIdentifies(t *testing.T) {
	hits, online := 0, true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		if r.UserAgent() != "Teste/1" || r.URL.Path != "/3/2/1.png" || !online {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(png))
	}))
	defer srv.Close()
	h := New(t.TempDir(), "Teste/1")
	h.SetTemplate(srv.URL + "/{z}/{x}/{y}.png")
	for range 3 {
		if w := get(h, "/tiles/3/2/1.png"); w.Code != 200 || w.Body.String() != png || w.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("%d %q", w.Code, w.Body)
		}
	}
	if hits != 1 {
		t.Errorf("%d downloads do mesmo bloco", hits)
	}
	online = false
	if w := get(h, "/tiles/3/2/2.png"); w.Code != http.StatusBadGateway {
		t.Errorf("código %d", w.Code)
	}
}

func TestRejectsInvalidPaths(t *testing.T) {
	h := New(t.TempDir(), "x")
	h.SetTemplate("http://127.0.0.1:1/{z}/{x}/{y}.png")
	for _, p := range []string{"/tiles/1/9/0.png", "/tiles/../../etc/passwd", "/tiles/a/b/c.png", "/tiles/99/0/0.png"} {
		if w := get(h, p); w.Code != http.StatusNotFound {
			t.Errorf("%s -> %d", p, w.Code)
		}
	}
}
