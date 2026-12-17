package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/ivan/rmm/internal/agent/client"
	"github.com/ivan/rmm/internal/agent/config"
	"github.com/ivan/rmm/internal/agent/rustdesk"
	"github.com/ivan/rmm/internal/agent/service"
	"github.com/ivan/rmm/internal/agent/updater"
)

func main() {
	if len(os.Args) < 2 {
		if service.IsServiceSession() {
			runAgent([]string{})
			return
		}
		printUsage()
		os.Exit(1)
	}

	sub := os.Args[1]
	args := os.Args[2:]

	switch sub {
	case "enroll":
		fs := flag.NewFlagSet("enroll", flag.ExitOnError)
		serverURL := fs.String("server", "", "Control plane enrollment URL (e.g. https://192.168.100.100:8443)")
		token := fs.String("token", "", "Bootstrap enrollment token (rmm_tok_...)")
		caFile := fs.String("ca", "", "Optional path to Root CA PEM file")
		dir := fs.String("dir", "", "Agent state directory (default C:\\ProgramData\\RMMAgent)")
		noRustDesk := fs.Bool("no-rustdesk", false, "Disable automatic bundled RustDesk installation on service startup")
		_ = fs.Parse(args)

		if *serverURL == "" || *token == "" {
			fmt.Fprintln(os.Stderr, "error: --server and --token are required")
			os.Exit(1)
		}
		paths := config.ResolvePaths(*dir)
		st, err := client.Enroll(context.Background(), *serverURL, *token, *caFile, paths)
		if err != nil {
			fmt.Fprintf(os.Stderr, "enrollment failed: %v\n", err)
			os.Exit(1)
		}
		if *noRustDesk {
			st.RustDeskDisabled = true
			if certPEM, err1 := os.ReadFile(paths.CertFile); err1 == nil {
				if keyPEM, err2 := os.ReadFile(paths.KeyFile); err2 == nil {
					if caPEM, err3 := os.ReadFile(paths.CAFile); err3 == nil {
						_ = config.SaveState(paths, st, certPEM, keyPEM, caPEM)
					}
				}
			}
		}
		fmt.Printf("Enrolled successfully!\n  Agent ID: %s\n  Org ID:   %s\n  WS URL:   %s\n  State:    %s\n",
			st.AgentID, st.OrgID, st.AgentWSURL, paths.StateFile)
		if st.RustDeskHost != "" || st.RustDeskInstallerURL != "" {
			fmt.Printf("  RustDesk: host=%s installer=%s\n", st.RustDeskHost, st.RustDeskInstallerURL)
		}

	case "run":
		runAgent(args)

	case "install":
		fs := flag.NewFlagSet("install", flag.ExitOnError)
		dir := fs.String("dir", "", "Optional custom state directory")
		withRustDesk := fs.Bool("with-rustdesk", true, "Automatically install and configure bundled RustDesk if enrolled")
		requireRustDesk := fs.Bool("require-rustdesk", false, "Fail installation if bundled RustDesk setup fails")
		_ = fs.Parse(args)
		if err := service.Install(*dir); err != nil {
			fmt.Fprintf(os.Stderr, "install failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Windows Service 'RMMAgent' installed successfully.")
		if *withRustDesk {
			paths := config.ResolvePaths(*dir)
			if st, err := config.LoadState(paths); err == nil && (st.RustDeskInstallerURL != "" || st.RustDeskConfig != "") {
				res, err := rustdesk.EnsureInstalledAndConfigured(context.Background(), st, paths, func(format string, a ...any) {
					fmt.Printf("[rustdesk] "+format+"\n", a...)
				})
				if err != nil {
					fmt.Fprintf(os.Stderr, "warning: bundled RustDesk setup failed: %v\n", err)
					if *requireRustDesk {
						os.Exit(1)
					}
				} else if res != nil {
					fmt.Printf("RustDesk ready: exe=%s service=%s sidecar=%v configured=%v peer_id=%s\n",
						res.ExePath, res.ServiceName, res.Sidecar, res.Configured, res.PeerID)
				}
			}
		}

	case "install-rustdesk":
		fs := flag.NewFlagSet("install-rustdesk", flag.ExitOnError)
		dir := fs.String("dir", "", "Agent state directory")
		_ = fs.Parse(args)
		paths := config.ResolvePaths(*dir)
		st, err := config.LoadState(paths)
		if err != nil {
			fmt.Fprintf(os.Stderr, "load enrolled state failed (%s): %v\n", paths.StateFile, err)
			os.Exit(1)
		}
		res, err := rustdesk.EnsureInstalledAndConfigured(context.Background(), st, paths, func(format string, a ...any) {
			fmt.Printf("[rustdesk] "+format+"\n", a...)
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "install-rustdesk failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Printf("RustDesk ready: exe=%s service=%s sidecar=%v configured=%v peer_id=%s\n",
			res.ExePath, res.ServiceName, res.Sidecar, res.Configured, res.PeerID)

	case "uninstall":
		if err := service.Uninstall(); err != nil {
			fmt.Fprintf(os.Stderr, "uninstall failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Windows Service 'RMMAgent' removed.")

	case "start":
		if err := service.Start(); err != nil {
			fmt.Fprintf(os.Stderr, "start failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Windows Service 'RMMAgent' started.")

	case "stop":
		if err := service.Stop(); err != nil {
			fmt.Fprintf(os.Stderr, "stop failed: %v\n", err)
			os.Exit(1)
		}
		fmt.Println("Windows Service 'RMMAgent' stopped.")

	case "apply-update":
		fs := flag.NewFlagSet("apply-update", flag.ExitOnError)
		target := fs.String("target", "", "Active agent executable path")
		slotB := fs.String("slot-b", "", "Staged Slot B binary path")
		slotA := fs.String("slot-a", "", "Slot A rollback backup path")
		stateDir := fs.String("state-dir", "", "Agent state directory")
		svcName := fs.String("service", "RMMAgent", "Windows Service name")
		ver := fs.String("version", "", "Expected target agent version")
		_ = fs.Parse(args)
		if err := updater.ApplyUpdate(*target, *slotB, *slotA, *stateDir, *svcName, *ver); err != nil {
			fmt.Fprintf(os.Stderr, "apply-update failed: %v\n", err)
			os.Exit(1)
		}

	case "watchdog":
		fs := flag.NewFlagSet("watchdog", flag.ExitOnError)
		dir := fs.String("dir", "", "Agent state directory")
		svcName := fs.String("service", "RMMAgent", "Windows Service name")
		_ = fs.Parse(args)
		paths := config.ResolvePaths(*dir)
		if err := updater.RunWatchdogCheck(paths.Dir, *svcName); err != nil {
			fmt.Fprintf(os.Stderr, "watchdog check warning: %v\n", err)
			os.Exit(1)
		}

	default:
		printUsage()
		os.Exit(1)
	}
}

func runAgent(args []string) {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	dir := fs.String("dir", "", "Agent state directory")
	_ = fs.Parse(args)

	paths := config.ResolvePaths(*dir)
	_ = os.MkdirAll(paths.Dir, 0o700)

	var logWriter io.Writer = os.Stdout
	if lf, err := os.OpenFile(paths.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); err == nil {
		if service.IsServiceSession() {
			logWriter = lf
		} else {
			logWriter = io.MultiWriter(os.Stdout, lf)
		}
		defer func() { _ = lf.Close() }()
	}
	logger := slog.New(slog.NewTextHandler(logWriter, &slog.HandlerOptions{Level: slog.LevelInfo}))

	ag, err := client.NewAgent(paths, logger)
	if err != nil {
		logger.Error("agent initialization failed", "err", err)
		os.Exit(1)
	}

	if service.IsServiceSession() {
		if err := service.RunAsService(logger, ag.Run); err != nil {
			logger.Error("Windows Service failed", "err", err)
			os.Exit(1)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := ag.Run(ctx); err != nil {
		logger.Error("agent exited with error", "err", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`Usage: rmm-agent <command> [flags]

Commands:
  enroll      Enroll endpoint with bootstrap token and obtain mTLS identity
  run         Run agent in foreground (or invoked by Windows SCM)
  install           Install RMMAgent as an auto-start LocalSystem Windows Service (and bundled RustDesk)
  install-rustdesk  Download, install, and configure bundled RustDesk from the enrolled control plane
  start       Start the RMMAgent Windows Service
  stop        Stop the RMMAgent Windows Service
  uninstall   Stop and remove the RMMAgent Windows Service`)
}
