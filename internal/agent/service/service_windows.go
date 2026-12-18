//go:build windows

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"time"

	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

const (
	ServiceName        = "RMMAgent"
	ServiceDisplayName = "RMM Endpoint Agent"
	ServiceDescription = "Remote Monitoring and Management Endpoint Service (mTLS Script & Deployment Engine)"
)

func IsServiceSession() bool {
	isSvc, err := svc.IsWindowsService()
	return err == nil && isSvc
}

type winService struct {
	runFn  func(ctx context.Context) error
	logger *slog.Logger
}

func (ws *winService) Execute(args []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		errCh <- ws.runFn(ctx)
	}()

	changes <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}
	ws.logger.Info("Windows Service entered RUNNING state")

	for {
		select {
		case err := <-errCh:
			if err != nil {
				ws.logger.Error("service runtime exited with error", "err", err)
				return false, 1
			}
			return false, 0
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				changes <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				ws.logger.Info("received SCM stop/shutdown signal")
				changes <- svc.Status{State: svc.StopPending}
				cancel()
				select {
				case <-errCh: //nolint:errcheck // draining runtime exit during SCM stop
				case <-time.After(10 * time.Second):
				}
				return false, 0
			}
		}
	}
}

func RunAsService(logger *slog.Logger, runFn func(ctx context.Context) error) error {
	return svc.Run(ServiceName, &winService{runFn: runFn, logger: logger})
}

// Install registers RMMAgent as an auto-start LocalSystem Windows Service with crash-restart recovery actions.
func Install(configDir string) error {
	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM (run as Administrator): %w", err)
	}
	defer func() { _ = m.Disconnect() }()

	var args []string
	if configDir != "" {
		args = []string{"run", "--dir", configDir}
	} else {
		args = []string{"run"}
	}

	s, err := m.OpenService(ServiceName)
	if err == nil {
		_ = s.Close()
		return fmt.Errorf("service %s is already installed", ServiceName)
	}

	s, err = m.CreateService(ServiceName, exePath, mgr.Config{
		StartType:   mgr.StartAutomatic,
		DisplayName: ServiceDisplayName,
		Description: ServiceDescription,
	}, args...)
	if err != nil {
		return fmt.Errorf("create service: %w", err)
	}
	defer func() { _ = s.Close() }()

	// Configure automatic SCM recovery actions on crash (restart after 5s, 15s, 30s).
	_ = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 15 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 30 * time.Second},
	}, 86400)

	return nil
}

func Uninstall() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return fmt.Errorf("service %s is not installed", ServiceName)
	}
	defer func() { _ = s.Close() }()
	_, _ = s.Control(svc.Stop)
	return s.Delete()
}

func Start() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	return s.Start()
}

func Stop() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer func() { _ = m.Disconnect() }()
	s, err := m.OpenService(ServiceName)
	if err != nil {
		return err
	}
	defer func() { _ = s.Close() }()
	status, err := s.Control(svc.Stop)
	if err != nil {
		return err
	}
	deadline := time.Now().Add(15 * time.Second)
	for status.State != svc.Stopped {
		if time.Now().After(deadline) {
			return errors.New("timed out waiting for service to stop")
		}
		time.Sleep(300 * time.Millisecond)
		status, err = s.Query()
		if err != nil {
			return err
		}
	}
	return nil
}
