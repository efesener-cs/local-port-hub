package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListeners(t *testing.T) {
	s := `LISTEN 0 128 127.0.0.1:3300 0.0.0.0:* users:(("grafana",pid=1,fd=4))
LISTEN 0 128 [::1]:3300 [::]:*
LISTEN 0 128 0.0.0.0:17670 0.0.0.0:*
LISTEN 0 128 192.168.0.1:53 0.0.0.0:*
LISTEN 0 128 *:8080 *:*`
	r := parseListeners(s, 17670)
	if len(r) != 2 || len(r[3300].Addresses) != 2 || r[3300].Process != "grafana" || !r[8080].Active {
		t.Fatalf("%+v", r)
	}
}
func TestReadOnlyAndHost(t *testing.T) {
	s := Store{labels: map[int]Label{}}
	h := s.handler(17670)
	r := httptest.NewRequest(http.MethodPut, "http://localhost:17670/api/labels/3300", strings.NewReader(`{"name":"Example Grafana","scheme":"http"}`))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 405 && w.Code != 404 {
		t.Fatal(w.Code, w.Body.String())
	}
	r = httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal(w.Code)
	}
}
func TestDockerMapping(t *testing.T) {
	out := "windows\t3389/tcp, 127.0.0.1:18006->8006/tcp\napp\t0.0.0.0:8080->80/tcp, [::]:8080->80/tcp, 192.168.1.2:9000->80/tcp, 0.0.0.0:9999->99/udp"
	got := parseDockerPorts(out)
	if len(got) != 2 || got[18006] != "windows" || got[8080] != "app" {
		t.Fatal(got)
	}
}
func TestFavicon(t *testing.T) {
	s := Store{labels: map[int]Label{}}
	r := httptest.NewRequest(http.MethodGet, "http://localhost/favicon.svg", nil)
	w := httptest.NewRecorder()
	s.handler(17670).ServeHTTP(w, r)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/svg+xml" || !strings.Contains(w.Body.String(), "<svg") {
		t.Fatal(w.Code, w.Body.String())
	}
}
