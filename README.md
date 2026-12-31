# Local Port Hub

A lightweight Linux local service directory with a Go HTTP backend and embedded HTML/CSS/JS. No runtime dependencies except Linux iproute2 (`ss`).

## Architecture

The Go app reads local TCP listeners with `ss -H -ltnp` on demand (reload), groups by numeric port, associates visible process names, Docker published port names, known ports and optional local aliases, and serves direct browser links. It doesn't probe arbitrary endpoints, claim that a listener is HTTP, or change existing services. The panel and API are read-only. Optional aliases and protocols can be provided in `~/.local/share/local-port-hub/labels.json`; these are read-only and may need updating if an unrelated project reuses a port. Use `LOCAL_PORT_HUB_FRONT_PORT=80` to hide the dashboard’s reverse-proxy port.

The backend listens at `127.0.0.1:17670`. Caddy is optional and only forwards the dashboard's HTTP requests on port 80; browser links still go directly to each service's real port. The supplied Caddyfile is an example for a local-only listener, not an instruction to replace any existing config.

## Run

```sh
go test ./...
go build -o local-port-hub .
./local-port-hub
```

Open http://localhost:17670/ . To put the dashboard on bare http://localhost/, merge the supplied Caddyfile into a Caddy installation and validate/reload it. Backend deliberately binds loopback and rejects non-local host headers; no mutation endpoints are provided.
