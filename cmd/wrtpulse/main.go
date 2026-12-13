package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jyeager/wrtpulse/internal/alert"
	"github.com/jyeager/wrtpulse/internal/api"
	"github.com/jyeager/wrtpulse/internal/auth"
	"github.com/jyeager/wrtpulse/internal/config"
	"github.com/jyeager/wrtpulse/internal/crypto"
	"github.com/jyeager/wrtpulse/internal/devices"
	"github.com/jyeager/wrtpulse/internal/discovery"
	"github.com/jyeager/wrtpulse/internal/geoip"
	"github.com/jyeager/wrtpulse/internal/metrics"
	"github.com/jyeager/wrtpulse/internal/oui"
	"github.com/jyeager/wrtpulse/internal/seed"
	"github.com/jyeager/wrtpulse/internal/store"
	"github.com/jyeager/wrtpulse/internal/syslog"
	"github.com/jyeager/wrtpulse/web"
)

func main() {
	if handled, err := runCLI(os.Args[1:]); handled {
		if err != nil {
			slog.Error("wrtpulse CLI failed", "err", err)
			os.Exit(1)
		}
		return
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	if err := run(logger); err != nil {
		logger.Error("wrtpulse exited with error", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	cipher, err := crypto.LoadMasterKey(cfg.DataDir, cfg.SecretKey, cfg.SecretKeyFile)
	if err != nil {
		return err
	}
	keyMeta := cipher.Metadata()
	logger.Info("loaded master encryption key",
		"source", keyMeta.Source,
		"separated_from_db", keyMeta.SeparatedFromDB,
		"fingerprint", keyMeta.Fingerprint,
	)

	st, err := store.Open(ctx, cfg.DBPath, cipher)
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := st.Close(); closeErr != nil {
			logger.Warn("failed to close sqlite store", "err", closeErr)
		}
	}()

	seedRes, err := seed.ApplyFile(ctx, cfg.SeedFile, st, os.Getenv)
	if err != nil {
		return err
	}
	if seedRes.Imported > 0 || seedRes.Skipped > 0 {
		logger.Info("applied seed config", "file", cfg.SeedFile, "imported", seedRes.Imported, "skipped", seedRes.Skipped)
	}

	// Instant startup hydration from persisted SQLite metadata (PRD 0001).
	env, err := st.LoadEnvironment(ctx)
	if err != nil {
		return err
	}
	logger.Info("hydrated environment on startup",
		"nodes", len(env.Nodes),
		"vlans", len(env.VLANs),
		"dhcp_servers", len(env.DHCPServers),
		"wireless_vifs", len(env.WirelessVIFs),
		"topology_devices", len(env.TopologyDevices),
		"topology_links", len(env.TopologyLinks),
	)

	webFS, err := web.DistFS()
	if err != nil {
		return err
	}

	ouiDB, err := oui.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	ouiStatus := ouiDB.Status()
	logger.Info("loaded offline MAC OUI database", "source", ouiStatus.Source, "entries", ouiStatus.EntryCount)

	geoMgr := geoip.Open(cfg.DataDir)
	geoStatus := geoMgr.Status()
	logger.Info("initialized offline GeoIP manager", "city_loaded", geoStatus.CityLoaded, "asn_loaded", geoStatus.ASNLoaded)

	policy := auth.NewPolicy(st, cfg.TrustedProxies, cfg.InternalCIDRs)
	disc := discovery.NewService(st, logger)
	devSvc := devices.NewService(st, ouiDB, logger)
	devSvc.StartBackgroundSync(ctx)
	metSvc := metrics.NewService(st, geoMgr, logger)
	metSvc.StartBackgroundPolling(ctx)
	sysSvc := syslog.NewService(st, devSvc, logger)
	alrtEng := alert.NewEngine(st, metSvc, logger)
	sysSvc.SetAlertCallback(alrtEng.EvaluateSyslogBatch)
	alrtEng.Start(ctx)
	sysSvc.Start(ctx)
	if rawInterval := os.Getenv("WRTPULSE_DRIFT_REFRESH_INTERVAL"); rawInterval != "" {
		if d, parseErr := time.ParseDuration(rawInterval); parseErr == nil && d > 0 {
			logger.Info("periodic environment drift refresh enabled", "interval", d.String())
			disc.StartPeriodicRefresh(ctx, d)
		}
	}
	apiSrv := api.NewServer(st, policy, disc, webFS)
	apiSrv.SetDataDir(cfg.DataDir)
	apiSrv.SetDevicesService(devSvc)
	apiSrv.SetMetricsService(metSvc)
	apiSrv.SetSyslogAndAlertServices(sysSvc, alrtEng)

	httpSrv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           apiSrv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("wrtpulse HTTP server listening", "addr", cfg.ListenAddr, "data_dir", cfg.DataDir)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case <-ctx.Done():
		logger.Info("received shutdown signal, draining HTTP server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	case err := <-errCh:
		return err
	}
}
