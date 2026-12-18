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
	"github.com/jyeager/wrtpulse/internal/dns"
	"github.com/jyeager/wrtpulse/internal/firmware"
	"github.com/jyeager/wrtpulse/internal/geoip"
	"github.com/jyeager/wrtpulse/internal/metrics"
	"github.com/jyeager/wrtpulse/internal/oui"
	"github.com/jyeager/wrtpulse/internal/seed"
	"github.com/jyeager/wrtpulse/internal/speedtest"
	"github.com/jyeager/wrtpulse/internal/store"
	"github.com/jyeager/wrtpulse/internal/syslog"
	"github.com/jyeager/wrtpulse/internal/wifi"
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
	// Revoke any local break-glass admin sessions on startup/reboot (SSO sessions are preserved).
	if cleared, err := st.DeleteBreakGlassSessions(ctx); err == nil && cleared > 0 {
		logger.Info("revoked break-glass admin sessions on startup", "count", cleared)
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
	wifiSvc := wifi.NewService(st, logger)
	wifiSvc.StartBackgroundPolling(ctx)
	dnsSvc := dns.NewService(st, logger)
	sysSvc.SetDNSCallback(dnsSvc.IngestSyslogBatch)
	dnsSvc.Start(ctx)
	fwSvc := firmware.NewService(st, logger)
	fwSvc.SetOnChecked(alrtEng.EvaluateFirmwareStatus)
	fwSvc.Start(ctx)
	stSvc := speedtest.NewService(st, logger)
	stSvc.Start(ctx)
	startOfflineDBAutoUpdater(ctx, st, ouiDB, geoMgr, logger)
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
	apiSrv.SetWiFiService(wifiSvc)
	apiSrv.SetDNSService(dnsSvc)
	apiSrv.SetFirmwareService(fwSvc)
	apiSrv.SetSpeedTestService(stSvc)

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

// startOfflineDBAutoUpdater periodically checks opt-in auto-update toggles for the offline
// MAC OUI and GeoIP/ASN databases and refreshes them when older than the configured cadence.
func startOfflineDBAutoUpdater(ctx context.Context, st *store.Store, ouiDB *oui.Database, geoMgr *geoip.Manager, logger *slog.Logger) {
	checkOnce := func() {
		if devCfg, err := st.GetDeviceSettings(ctx); err == nil && devCfg.AutoUpdateOUI {
			days := devCfg.OUIUpdateDays
			if days < 1 {
				days = 30
			}
			interval := time.Duration(days) * 24 * time.Hour
			status := ouiDB.Status()
			if status.Source != "custom" || time.Since(status.UpdatedAt) >= interval {
				dlCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
				newSt, dlErr := ouiDB.DownloadLatest(dlCtx)
				cancel()
				if dlErr != nil {
					logger.Warn("auto-update MAC OUI database failed", "err", dlErr)
				} else {
					backfilled, _ := st.BackfillOUIVendors(ctx, ouiDB.Lookup)
					logger.Info("auto-updated MAC OUI database", "entries", newSt.EntryCount, "backfilled_interfaces", backfilled)
				}
			}
		}

		if metCfg, err := st.GetMetricsSettings(ctx); err == nil && metCfg.AutoUpdateGeoIP {
			days := metCfg.GeoIPUpdateDays
			if days < 1 {
				days = 30
			}
			interval := time.Duration(days) * 24 * time.Hour
			gSt := geoMgr.Status()
			needsGeo := !gSt.CityLoaded || !gSt.ASNLoaded ||
				gSt.CityBuildAt.IsZero() || time.Since(gSt.CityBuildAt) >= interval ||
				gSt.ASNBuildAt.IsZero() || time.Since(gSt.ASNBuildAt) >= interval
			if needsGeo {
				dlCtx, cancel := context.WithTimeout(ctx, 90*time.Second)
				newGeo, dlErr := geoMgr.DownloadFreeDBIP(dlCtx)
				cancel()
				if dlErr != nil {
					logger.Warn("auto-update GeoIP/ASN database failed", "err", dlErr)
				} else {
					logger.Info("auto-updated GeoIP/ASN database", "city_loaded", newGeo.CityLoaded, "asn_loaded", newGeo.ASNLoaded)
				}
			}
		}
	}

	go func() {
		// Short initial delay so startup stays snappy, then check every 6 hours.
		select {
		case <-ctx.Done():
			return
		case <-time.After(30 * time.Second):
			checkOnce()
		}

		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				checkOnce()
			}
		}
	}()
}
