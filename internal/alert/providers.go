package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"text/template"
	"time"

	"github.com/jyeager/wrtpulse/internal/store"
)

// NotificationPayload is the provider-agnostic alert envelope formatted by Discord, Pushover, ntfy, and Webhook dispatchers.
type NotificationPayload struct {
	EventID   string         `json:"event_id,omitempty"`
	RuleName  string         `json:"rule_name"`
	Category  string         `json:"category,omitempty"`
	Severity  string         `json:"severity"` // info, warning, critical
	State     string         `json:"state"`    // firing, resolved, test
	Title      string         `json:"title"`
	Summary    string         `json:"summary"`
	NodeName   string         `json:"node_name,omitempty"`
	SourceHost string         `json:"source_host,omitempty"`
	Timestamp  time.Time      `json:"timestamp"`
	Context    map[string]any `json:"context,omitempty"`
}

func resolveSourceHost() string {
	for _, envKey := range []string{"WRTPULSE_HOST_NAME", "WRTPULSE_HOST"} {
		if v := strings.TrimSpace(os.Getenv(envKey)); v != "" {
			return v
		}
	}
	if h, err := os.Hostname(); err == nil {
		return strings.TrimSpace(h)
	}
	return ""
}

var httpClient = &http.Client{Timeout: 10 * time.Second}

// SendToChannel formats and dispatches payload to a configured alert channel with a 10s timeout.
func SendToChannel(ctx context.Context, ch store.AlertChannel, payload NotificationPayload) (int, error) {
	if payload.Timestamp.IsZero() {
		payload.Timestamp = time.Now().UTC()
	}
	if strings.TrimSpace(payload.SourceHost) == "" {
		payload.SourceHost = resolveSourceHost()
	}
	var (
		req *http.Request
		err error
	)
	switch ch.Provider {
	case "discord":
		req, err = buildDiscordRequest(ctx, ch.Config, payload)
	case "pushover":
		req, err = buildPushoverRequest(ctx, ch.Config, payload)
	case "ntfy":
		req, err = buildNtfyRequest(ctx, ch.Config, payload)
	case "webhook":
		req, err = buildWebhookRequest(ctx, ch.Config, payload)
	default:
		return 0, fmt.Errorf("unsupported provider %q", ch.Provider)
	}
	if err != nil {
		return 0, err
	}

	resp, err := httpClient.Do(req)
	if err != nil {
		return 0, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return resp.StatusCode, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return resp.StatusCode, nil
}

// FormatDiscordBody builds the Discord rich embed JSON payload.
func FormatDiscordBody(cfg store.AlertChannelConfig, p NotificationPayload) ([]byte, error) {
	color := 0x3b82f6 // info blue
	switch {
	case p.State == "resolved":
		color = 0x22c55e // green recovery
	case p.Severity == "critical":
		color = 0xef4444 // red
	case p.Severity == "warning":
		color = 0xf59e0b // amber
	}

	fields := []map[string]any{
		{"name": "Severity", "value": strings.ToUpper(p.Severity), "inline": true},
		{"name": "Status", "value": strings.ToUpper(p.State), "inline": true},
	}
	if p.NodeName != "" {
		fields = append(fields, map[string]any{"name": "OpenWRT Node", "value": p.NodeName, "inline": true})
	}
	if p.RuleName != "" {
		fields = append(fields, map[string]any{"name": "Rule", "value": p.RuleName, "inline": true})
	}
	if p.SourceHost != "" {
		fields = append(fields, map[string]any{"name": "wrtpulse Host", "value": p.SourceHost, "inline": true})
	}

	username := strings.TrimSpace(cfg.Username)
	if username == "" {
		username = "wrtpulse"
	}

	footerText := "wrtpulse OpenWRT Monitor"
	if p.SourceHost != "" {
		footerText = fmt.Sprintf("wrtpulse OpenWRT Monitor · %s", p.SourceHost)
	}

	body := map[string]any{
		"username": username,
		"embeds": []map[string]any{
			{
				"title":       p.Title,
				"description": p.Summary,
				"color":       color,
				"fields":      fields,
				"timestamp":   p.Timestamp.UTC().Format(time.RFC3339),
				"footer":      map[string]any{"text": footerText},
			},
		},
	}
	return json.Marshal(body)
}

func buildDiscordRequest(ctx context.Context, cfg store.AlertChannelConfig, p NotificationPayload) (*http.Request, error) {
	u := strings.TrimSpace(cfg.WebhookURL)
	if u == "" {
		return nil, fmt.Errorf("discord webhook_url is required")
	}
	raw, err := FormatDiscordBody(cfg, p)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

// FormatPushoverForm builds the Pushover API form values with automatic severity-to-priority mapping.
func FormatPushoverForm(cfg store.AlertChannelConfig, p NotificationPayload) (url.Values, error) {
	if strings.TrimSpace(cfg.AppToken) == "" || strings.TrimSpace(cfg.UserKey) == "" {
		return nil, fmt.Errorf("pushover app_token and user_key are required")
	}
	priority := "0"
	switch {
	case p.State == "resolved":
		priority = "-1"
	case p.Severity == "critical":
		priority = "1"
	case p.Severity == "info":
		priority = "-1"
	}
	msg := p.Summary
	if p.NodeName != "" {
		msg = fmt.Sprintf("[%s] %s", p.NodeName, msg)
	}
	if p.SourceHost != "" {
		msg = fmt.Sprintf("%s\nHost: %s", msg, p.SourceHost)
	}
	vals := url.Values{}
	vals.Set("token", strings.TrimSpace(cfg.AppToken))
	vals.Set("user", strings.TrimSpace(cfg.UserKey))
	vals.Set("title", p.Title)
	vals.Set("message", msg)
	vals.Set("priority", priority)
	if strings.TrimSpace(cfg.Sound) != "" {
		vals.Set("sound", strings.TrimSpace(cfg.Sound))
	}
	if strings.TrimSpace(cfg.Device) != "" {
		vals.Set("device", strings.TrimSpace(cfg.Device))
	}
	return vals, nil
}

func buildPushoverRequest(ctx context.Context, cfg store.AlertChannelConfig, p NotificationPayload) (*http.Request, error) {
	vals, err := FormatPushoverForm(cfg, p)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.pushover.net/1/messages.json", strings.NewReader(vals.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req, nil
}

// BuildNtfyHeaders returns the HTTP headers (Title, Priority, Tags, Click, Authorization) for an ntfy publish.
func BuildNtfyHeaders(cfg store.AlertChannelConfig, p NotificationPayload) map[string]string {
	prio := "3"
	tags := "warning"
	switch {
	case p.State == "resolved":
		prio = "2"
		tags = "white_check_mark"
	case p.Severity == "critical":
		prio = "5"
		tags = "rotating_light"
	case p.Severity == "info":
		prio = "2"
		tags = "information_source"
	}
	hdrs := map[string]string{
		"Title":    p.Title,
		"Priority": prio,
		"Tags":     tags,
	}
	if strings.TrimSpace(cfg.AuthToken) != "" {
		tok := strings.TrimSpace(cfg.AuthToken)
		if !strings.HasPrefix(strings.ToLower(tok), "bearer ") && !strings.HasPrefix(strings.ToLower(tok), "basic ") {
			tok = "Bearer " + tok
		}
		hdrs["Authorization"] = tok
	}
	if strings.TrimSpace(cfg.ClickURL) != "" {
		hdrs["Click"] = strings.TrimSpace(cfg.ClickURL)
	}
	return hdrs
}

func buildNtfyRequest(ctx context.Context, cfg store.AlertChannelConfig, p NotificationPayload) (*http.Request, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.ServerURL), "/")
	if base == "" {
		base = "https://ntfy.sh"
	}
	topic := strings.TrimLeft(strings.TrimSpace(cfg.Topic), "/")
	if topic == "" {
		return nil, fmt.Errorf("ntfy topic is required")
	}
	body := p.Summary
	if p.NodeName != "" {
		body = fmt.Sprintf("Node: %s\n%s", p.NodeName, body)
	}
	if p.SourceHost != "" {
		body = fmt.Sprintf("%s\nHost: %s", body, p.SourceHost)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/"+topic, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	for k, v := range BuildNtfyHeaders(cfg, p) {
		req.Header.Set(k, v)
	}
	return req, nil
}

// FormatWebhookBody renders either the custom Go text/template body or default JSON payload.
func FormatWebhookBody(cfg store.AlertChannelConfig, p NotificationPayload) ([]byte, error) {
	if strings.TrimSpace(cfg.BodyTemplate) == "" {
		return json.Marshal(p)
	}
	tmpl, err := template.New("webhook").Parse(cfg.BodyTemplate)
	if err != nil {
		return nil, fmt.Errorf("invalid webhook body template: %w", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, p); err != nil {
		return nil, fmt.Errorf("render webhook body template: %w", err)
	}
	return buf.Bytes(), nil
}

func buildWebhookRequest(ctx context.Context, cfg store.AlertChannelConfig, p NotificationPayload) (*http.Request, error) {
	u := strings.TrimSpace(cfg.URL)
	if u == "" {
		return nil, fmt.Errorf("webhook url is required")
	}
	method := strings.ToUpper(strings.TrimSpace(cfg.Method))
	if method != http.MethodPut {
		method = http.MethodPost
	}
	raw, err := FormatWebhookBody(cfg, p)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range cfg.Headers {
		if strings.TrimSpace(k) != "" {
			req.Header.Set(k, v)
		}
	}
	return req, nil
}
