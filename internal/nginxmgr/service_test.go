package nginxmgr

import "testing"

func TestValidateSiteFilename(t *testing.T) {
	valid := []string{"wrtpulse.conf", "my-app_01.conf", "disabled.conf.disabled"}
	for _, name := range valid {
		if _, err := ValidateSiteFilename(name); err != nil {
			t.Errorf("expected valid filename %q, got error: %v", name, err)
		}
	}

	invalid := []string{"", "../nginx.conf", "/etc/nginx/a.conf", "a.txt", "bad;rm.conf", "a/b.conf"}
	for _, name := range invalid {
		if _, err := ValidateSiteFilename(name); err == nil {
			t.Errorf("expected invalid filename %q to be rejected", name)
		}
	}
}

func TestParseSiteSummary(t *testing.T) {
	cfg := `
server {
    listen 8443 ssl;
    listen [::]:8443 ssl;
    server_name example.duckdns.org;
    ssl_certificate /etc/ssl/acme/example.crt;
    ssl_certificate_key /etc/ssl/acme/example.key;

    location / {
        proxy_pass http://192.0.2.10:8080;
    }
}
`
	s := ParseSiteSummary("wrtpulse.conf", cfg)
	if !s.Enabled || !s.HasTLS {
		t.Fatalf("expected enabled & TLS=true, got %+v", s)
	}
	if len(s.ServerNames) != 1 || s.ServerNames[0] != "example.duckdns.org" {
		t.Errorf("unexpected server_names: %+v", s.ServerNames)
	}
	if len(s.Listens) != 2 {
		t.Errorf("expected 2 listen directives, got %+v", s.Listens)
	}
	if len(s.Upstreams) != 1 || s.Upstreams[0] != "http://192.0.2.10:8080" {
		t.Errorf("unexpected upstreams: %+v", s.Upstreams)
	}
	if s.Kind != "http" {
		t.Errorf("expected kind=http, got %q", s.Kind)
	}

	streamCfg := `
stream {
    server {
        listen 47998 udp;
        proxy_pass 192.0.2.50:47998;
    }
}
`
	ss := ParseSiteSummary("sunshine-stream.conf", streamCfg)
	if ss.Kind != "stream" || ss.Scope != "conf.d" || len(ss.Listens) != 1 || len(ss.Upstreams) != 1 {
		t.Errorf("expected parsed stream site, got %+v", ss)
	}

	sd := parseSiteSummaryWithScope("stream.d", "game.conf", "server {\n    listen 47998 udp;\n    proxy_pass 192.0.2.50:47998;\n}\n")
	if sd.Kind != "stream" || sd.Scope != "stream.d" || len(sd.Listens) != 1 || len(sd.Upstreams) != 1 {
		t.Errorf("expected parsed stream.d site, got %+v", sd)
	}
}

func TestResolveSiteDir(t *testing.T) {
	if scope, dir := ResolveSiteDir("stream.d"); scope != "stream.d" || dir != "/etc/nginx/stream.d" {
		t.Errorf("unexpected stream.d dir: %q %q", scope, dir)
	}
	if scope, dir := ResolveSiteDir("../etc"); scope != "conf.d" || dir != "/etc/nginx/conf.d" {
		t.Errorf("expected invalid scope to fall back to conf.d, got %q %q", scope, dir)
	}
}
