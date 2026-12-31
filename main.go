package main

import (
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

//go:embed web/index.html web/favicon.svg
var assets embed.FS

type Label struct {
	Name   string `json:"name"`
	Scheme string `json:"scheme"`
}
type Port struct {
	Port      int      `json:"port"`
	Addresses []string `json:"addresses"`
	Process   string   `json:"process,omitempty"`
	Label     Label    `json:"label"`
	Source    string   `json:"source"`
	Container string   `json:"container,omitempty"`
	Active    bool     `json:"active"`
}
type Store struct {
	labels    map[int]Label
	frontPort int
}

var procPattern = regexp.MustCompile(`"([^"]+)",pid=`)

func isLocalBind(host string) bool {
	if host == "*" {
		return true
	}
	h := strings.Split(host, "%")[0]
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsUnspecified())
}
func parseListeners(output string, ownPort int) map[int]Port {
	result := map[int]Port{}
	for _, line := range strings.Split(output, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 || fields[0] != "LISTEN" {
			continue
		}
		addr := fields[3]
		colon := strings.LastIndex(addr, ":")
		if colon < 0 {
			continue
		}
		host := strings.Trim(addr[:colon], "[]")
		port, err := strconv.Atoi(addr[colon+1:])
		if err != nil || port < 1 || port > 65535 || port == ownPort || !isLocalBind(host) {
			continue
		}
		entry := result[port]
		entry.Port = port
		entry.Active = true
		found := false
		for _, a := range entry.Addresses {
			if a == host {
				found = true
			}
		}
		if !found {
			entry.Addresses = append(entry.Addresses, host)
		}
		if m := procPattern.FindStringSubmatch(line); len(m) > 1 && entry.Process == "" {
			entry.Process = m[1]
		}
		result[port] = entry
	}
	return result
}
func defaultLabel(port int) (Label, bool) {
	switch port {
	case 22:
		return Label{"SSH", "none"}, true
	case 53:
		return Label{"DNS", "none"}, true
	case 80:
		return Label{"HTTP", "http"}, true
	case 443:
		return Label{"HTTPS", "https"}, true
	case 3306:
		return Label{"MySQL", "none"}, true
	case 5432:
		return Label{"PostgreSQL", "none"}, true
	case 6379:
		return Label{"Redis", "none"}, true
	case 27017:
		return Label{"MongoDB", "none"}, true
	}
	return Label{"", "http"}, false
}

// Docker's listing includes only published host-port mappings.
// Exposed-only container ports and non-loopback IP bindings are excluded.
func parseDockerPorts(output string) map[int]string {
	result := map[int]string{}
	for _, line := range strings.Split(output, "\n") {
		parts := strings.SplitN(line, "\t", 2)
		if len(parts) != 2 {
			continue
		}
		for _, mapping := range strings.Split(parts[1], ",") {
			pair := strings.SplitN(strings.TrimSpace(mapping), "->", 2)
			if len(pair) != 2 || !strings.HasSuffix(pair[1], "/tcp") {
				continue
			}
			pos := strings.LastIndex(pair[0], ":")
			if pos < 0 || !isLocalBind(strings.Trim(pair[0][:pos], "[]")) {
				continue
			}
			n, err := strconv.Atoi(pair[0][pos+1:])
			if err == nil && n > 0 && n <= 65535 {
				result[n] = parts[0]
			}
		}
	}
	return result
}
func (s *Store) list(ownPort int) ([]Port, error) {
	out, err := exec.Command("ss", "-H", "-ltnp").Output()
	if err != nil {
		return nil, fmt.Errorf("port discovery: %w", err)
	}
	ports := parseListeners(string(out), ownPort)
	if s.frontPort > 0 {
		delete(ports, s.frontPort)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	dockerOut, err := exec.CommandContext(ctx, "docker", "ps", "--format", "{{.Names}}\t{{.Ports}}").Output()
	containers := map[int]string{}
	if err == nil {
		containers = parseDockerPorts(string(dockerOut))
	}
	for number, p := range ports {
		p.Label, p.Source = Label{"Bilinmeyen", "http"}, "unknown"
		if label, ok := defaultLabel(number); ok {
			p.Label, p.Source = label, "known-port"
		}
		if p.Process != "" {
			if p.Source != "known-port" {
				p.Label.Name = p.Process
			}
			p.Source = "process"
		}
		if container, ok := containers[number]; ok {
			p.Container = container
			p.Label.Name = container
			p.Source = "docker"
		}
		if label, ok := s.labels[number]; ok {
			if label.Name != "" {
				p.Label.Name = label.Name
				p.Source = "local-label"
			}
			if label.Scheme == "http" || label.Scheme == "https" || label.Scheme == "none" {
				p.Label.Scheme = label.Scheme
			}
		}
		ports[number] = p
	}
	rows := make([]Port, 0, len(ports))
	for _, p := range ports {
		rows = append(rows, p)
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].Port < rows[j].Port })
	return rows, nil
}
func allowedHost(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.Trim(host, "[]"))
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}
func jsonResponse(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
func (s *Store) handler(ownPort int) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/ports", func(w http.ResponseWriter, r *http.Request) {
		ports, err := s.list(ownPort)
		if err != nil {
			jsonResponse(w, 500, map[string]string{"error": err.Error()})
			return
		}
		jsonResponse(w, 200, ports)
	})
	mux.HandleFunc("GET /favicon.svg", func(w http.ResponseWriter, r *http.Request) {
		b, _ := assets.ReadFile("web/favicon.svg")
		w.Header().Set("Content-Type", "image/svg+xml")
		w.Header().Set("Cache-Control", "public, max-age=3600")
		w.Write(b)
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, _ := assets.ReadFile("web/index.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-inline'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(b)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowedHost(r.Host) {
			http.Error(w, "local host only", 403)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}
func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		log.Fatal(err)
	}
	path := filepath.Join(home, ".local", "share", "local-port-hub", "labels.json")
	if p := os.Getenv("LOCAL_PORT_HUB_LABELS"); p != "" {
		path = p
	}
	store := Store{labels: map[int]Label{}}
	if v := os.Getenv("LOCAL_PORT_HUB_FRONT_PORT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > 65535 {
			log.Fatal("invalid front port")
		}
		store.frontPort = n
	}
	if b, err := os.ReadFile(path); err == nil {
		if err = json.Unmarshal(b, &store.labels); err != nil {
			log.Fatal(err)
		}
	} else if !os.IsNotExist(err) {
		log.Fatal(err)
	}
	port := 17670
	if v := os.Getenv("LOCAL_PORT_HUB_PORT"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1024 || n > 65535 {
			log.Fatal("invalid port")
		}
		port = n
	}
	addr := fmt.Sprintf("127.0.0.1:%d", port)
	srv := http.Server{Addr: addr, Handler: store.handler(port), ReadHeaderTimeout: 5 * time.Second}
	log.Printf("Local Port Hub: http://%s", addr)
	log.Fatal(srv.ListenAndServe())
}
