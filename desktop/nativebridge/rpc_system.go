package nativebridge

import (
	"context"
	"errors"
	"path/filepath"

	"github.com/AlexGalhardo/stuarty/core/command"
	desktopservice "github.com/AlexGalhardo/stuarty/desktop/service"
	"github.com/AlexGalhardo/stuarty/desktop/update"
	"github.com/AlexGalhardo/stuarty/service"
	"github.com/AlexGalhardo/stuarty/web/app/agentdocs"
)

type updateStatusResult struct {
	Version    string `json:"version"`
	Configured bool   `json:"configured"`
	AutoCheck  bool   `json:"auto_check"`
	State      string `json:"state"`
	Available  string `json:"available,omitempty"`
	Notes      string `json:"notes,omitempty"`
}

type stagedInstaller struct{}

func (stagedInstaller) Install(_ context.Context, _ update.Artifact) error {
	return update.ErrInstallFailed
}

type updateCheckRequest struct {
	AutoCheck bool `json:"auto_check,omitempty"`
}

func (s *session) callSystem(ctx context.Context, method, payload string) (any, bool, error) {
	switch method {
	case "desktop.service_get":
		return runRPC(payload, func(_ struct{}) (desktopservice.Settings, error) {
			reg := s.serviceRegistrar()
			cur := desktopservice.Load(s.desktopStateDir())
			return desktopservice.Reconcile(cur, reg), nil
		})
	case "desktop.service_set":
		return runRPC(payload, func(req desktopservice.Settings) (desktopservice.Settings, error) {
			reg := s.serviceRegistrar()
			applied, err := desktopservice.Apply(req, reg)
			if err != nil {
				return applied, &service.Error{Code: command.CodeInternal, Message: err.Error()}
			}
			if err := desktopservice.Save(s.desktopStateDir(), applied); err != nil {
				return applied, &service.Error{Code: command.CodeInternal, Message: err.Error()}
			}
			return applied, nil
		})
	case "desktop.update_status":
		return runRPC(payload, func(req updateCheckRequest) (updateStatusResult, error) {
			_, err := update.FromBuild(agentdocs.Version, s.updateStagingDir(), req.AutoCheck, stagedInstaller{})
			return updateStatusResult{
				Version:    agentdocs.Version,
				Configured: err == nil,
				AutoCheck:  req.AutoCheck,
				State:      "idle",
			}, nil
		})
	case "desktop.update_check":
		return runRPC(payload, func(req updateCheckRequest) (updateStatusResult, error) {
			return s.checkDesktopUpdate(ctx, req)
		})
	default:
		return nil, false, nil
	}
}

func (s *session) checkDesktopUpdate(ctx context.Context, req updateCheckRequest) (updateStatusResult, error) {
	cfg, err := update.FromBuild(agentdocs.Version, s.updateStagingDir(), true, stagedInstaller{})
	if err != nil {
		if errors.Is(err, update.ErrNotConfigured) {
			return updateStatusResult{
				Version:    agentdocs.Version,
				Configured: false,
				AutoCheck:  req.AutoCheck,
				State:      "not_configured",
			}, nil
		}
		return updateStatusResult{}, &service.Error{Code: command.CodeInternal, Message: err.Error()}
	}
	client, err := update.New(cfg)
	if err != nil {
		if errors.Is(err, update.ErrNotConfigured) {
			return updateStatusResult{
				Version:    agentdocs.Version,
				Configured: false,
				AutoCheck:  req.AutoCheck,
				State:      "not_configured",
			}, nil
		}
		return updateStatusResult{}, &service.Error{Code: command.CodeInternal, Message: err.Error()}
	}
	offer, err := client.CheckNow(ctx)
	if err != nil {
		if errors.Is(err, update.ErrNotNewer) {
			return updateStatusResult{
				Version:    agentdocs.Version,
				Configured: true,
				AutoCheck:  req.AutoCheck,
				State:      "up_to_date",
			}, nil
		}
		return updateStatusResult{}, &service.Error{Code: command.CodeInternal, Message: err.Error()}
	}
	if offer == nil {
		return updateStatusResult{
			Version:    agentdocs.Version,
			Configured: true,
			AutoCheck:  req.AutoCheck,
			State:      "up_to_date",
		}, nil
	}
	return updateStatusResult{
		Version:    agentdocs.Version,
		Configured: true,
		AutoCheck:  req.AutoCheck,
		State:      "available",
		Available:  offer.Version,
		Notes:      offer.Notes,
	}, nil
}

func (s *session) desktopStateDir() string {
	return filepath.Join(string(s.owner.Dir), "desktop-state")
}

func (s *session) updateStagingDir() string {
	return filepath.Join(s.desktopStateDir(), "updates")
}

func (s *session) serviceRegistrar() desktopservice.Registrar {
	if s.registrar != nil {
		return s.registrar
	}
	s.registrar = defaultServiceRegistrar()
	return s.registrar
}
