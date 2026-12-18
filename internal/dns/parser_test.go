package dns

import "testing"

func TestParseDnsmasqLine(t *testing.T) {
	cases := []struct {
		name    string
		app     string
		msg     string
		wantOK  bool
		wantKnd string
		wantDom string
		wantQ   string
		wantIP  string
		wantUp  string
		wantAns string
	}{
		{
			name:    "standard A query",
			app:     "dnsmasq",
			msg:     "query[A] api.github.com from 192.0.2.50",
			wantOK:  true,
			wantKnd: "query",
			wantDom: "api.github.com",
			wantQ:   "A",
			wantIP:  "192.0.2.50",
		},
		{
			name:    "HTTPS query",
			app:     "dnsmasq",
			msg:     "query[HTTPS] apple.com from 192.0.2.25",
			wantOK:  true,
			wantKnd: "query",
			wantDom: "apple.com",
			wantQ:   "HTTPS",
			wantIP:  "192.0.2.25",
		},
		{
			name:    "forwarded upstream",
			app:     "dnsmasq",
			msg:     "forwarded api.github.com to 1.1.1.1",
			wantOK:  true,
			wantKnd: "forwarded",
			wantDom: "api.github.com",
			wantUp:  "1.1.1.1",
		},
		{
			name:    "cached answer",
			app:     "dnsmasq",
			msg:     "cached api.github.com is 198.51.100.10",
			wantOK:  true,
			wantKnd: "cached",
			wantDom: "api.github.com",
			wantAns: "198.51.100.10",
		},
		{
			name:    "reply nxdomain",
			app:     "dnsmasq",
			msg:     "reply nonexistent.example is NXDOMAIN",
			wantOK:  true,
			wantKnd: "reply",
			wantDom: "nonexistent.example",
			wantAns: "NXDOMAIN",
		},
		{
			name:    "config blocked",
			app:     "dnsmasq",
			msg:     "config ads.tracker.example is 0.0.0.0",
			wantOK:  true,
			wantKnd: "blocked",
			wantDom: "ads.tracker.example",
			wantAns: "0.0.0.0",
		},
		{
			name:    "local hosts",
			app:     "dnsmasq",
			msg:     "/etc/hosts nas.lan is 192.0.2.10",
			wantOK:  true,
			wantKnd: "local",
			wantDom: "nas.lan",
			wantAns: "192.0.2.10",
		},
		{
			name:   "ignore dhcp",
			app:    "dnsmasq-dhcp",
			msg:    "DHCPACK(br-lan) 192.0.2.50 00:11:22:33:44:55 host",
			wantOK: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ParseDnsmasqLine(tc.app, tc.msg)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (got %+v)", ok, tc.wantOK, got)
			}
			if !ok {
				return
			}
			if got.Kind != tc.wantKnd || got.Domain != tc.wantDom || got.QueryType != tc.wantQ ||
				got.ClientIP != tc.wantIP || got.Upstream != tc.wantUp || got.Answer != tc.wantAns {
				t.Errorf("got %+v, want kind=%q dom=%q q=%q ip=%q up=%q ans=%q",
					got, tc.wantKnd, tc.wantDom, tc.wantQ, tc.wantIP, tc.wantUp, tc.wantAns)
			}
		})
	}
}
