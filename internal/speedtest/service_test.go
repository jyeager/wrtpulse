package speedtest

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/store"
)

func TestRunSpeedTestAndSchedule(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("CF-RAY", "1234567890-IAD")
		switch r.URL.Path {
		case "/__down":
			n, _ := strconv.Atoi(r.URL.Query().Get("bytes"))
			if n > 256*1024 {
				n = 256 * 1024 // keep unit test fast
			}
			w.WriteHeader(http.StatusOK)
			if n > 0 {
				_, _ = w.Write(make([]byte, n))
			}
		case "/__up":
			_, _ = io.Copy(io.Discard, r.Body)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	dir := t.TempDir()
	ciph, err := crypto.LoadOrCreateMasterKey(dir, "unit-test-master-key")
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	st, err := store.Open(ctx, filepath.Join(dir, "test.db"), ciph)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer func() { _ = st.Close() }()

	svc := NewService(st, nil)
	svc.baseURL = srv.URL

	rec, err := svc.RunTest(ctx, "manual")
	if err != nil {
		t.Fatalf("RunTest failed: %v", err)
	}
	if rec.Status != "ok" || rec.DownloadMbps <= 0 || rec.UploadMbps <= 0 || rec.ServerName != "Cloudflare (IAD)" {
		t.Fatalf("unexpected speed test record: %+v", rec)
	}

	cfg, err := svc.SetSchedule(ctx, true, 12)
	if err != nil || !cfg.Enabled || cfg.IntervalHours != 12 {
		t.Fatalf("unexpected schedule config: %+v (err=%v)", cfg, err)
	}

	hist, err := svc.GetHistory(ctx, "7d")
	if err != nil {
		t.Fatalf("GetHistory failed: %v", err)
	}
	if len(hist.History) != 1 || hist.Latest == nil || hist.Summary.Count != 1 {
		t.Fatalf("unexpected history response: %+v", hist)
	}
}
