package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	DefaultLightPrimary   = "#0f62fe"
	DefaultLightSecondary = "#393939"
	DefaultDarkPrimary    = "#78a9ff"
	DefaultDarkSecondary  = "#6f6f6f"
)

// UIBranding holds console color settings and asset presence flags (binary blobs are served separately).
type UIBranding struct {
	LightPrimary   string    `json:"light_primary"`
	LightSecondary string    `json:"light_secondary"`
	DarkPrimary    string    `json:"dark_primary"`
	DarkSecondary  string    `json:"dark_secondary"`
	HasIcon        bool      `json:"has_icon"`
	IconMIME       string    `json:"icon_mime,omitempty"`
	HasFavicon     bool      `json:"has_favicon"`
	FaviconMIME    string    `json:"favicon_mime,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
}

// BrandingAsset represents an uploaded binary icon or favicon stored in PostgreSQL.
type BrandingAsset struct {
	Data      []byte
	MIME      string
	UpdatedAt time.Time
}

func defaultUIBranding() UIBranding {
	return UIBranding{
		LightPrimary:   DefaultLightPrimary,
		LightSecondary: DefaultLightSecondary,
		DarkPrimary:    DefaultDarkPrimary,
		DarkSecondary:  DefaultDarkSecondary,
	}
}

// GetUIBranding returns the stored console branding configuration, falling back to Carbon defaults.
func (s *Store) GetUIBranding(ctx context.Context) (*UIBranding, error) {
	b := defaultUIBranding()
	var iconLen, favLen int
	err := s.pool.QueryRow(ctx, `
		SELECT light_primary, light_secondary, dark_primary, dark_secondary,
		       COALESCE(octet_length(icon_data), 0), icon_mime,
		       COALESCE(octet_length(favicon_data), 0), favicon_mime,
		       updated_at
		FROM ui_branding
		WHERE id = 1
	`).Scan(
		&b.LightPrimary, &b.LightSecondary, &b.DarkPrimary, &b.DarkSecondary,
		&iconLen, &b.IconMIME,
		&favLen, &b.FaviconMIME,
		&b.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &b, nil
		}
		return nil, err
	}
	b.HasIcon = iconLen > 0
	b.HasFavicon = favLen > 0
	return &b, nil
}

// UpdateUIBrandingColors updates the light/dark primary & secondary hex colors atomically.
func (s *Store) UpdateUIBrandingColors(ctx context.Context, lightPrimary, lightSecondary, darkPrimary, darkSecondary string) (*UIBranding, error) {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ui_branding (id, light_primary, light_secondary, dark_primary, dark_secondary, updated_at)
		VALUES (1, $1, $2, $3, $4, NOW())
		ON CONFLICT (id) DO UPDATE SET
			light_primary = EXCLUDED.light_primary,
			light_secondary = EXCLUDED.light_secondary,
			dark_primary = EXCLUDED.dark_primary,
			dark_secondary = EXCLUDED.dark_secondary,
			updated_at = NOW()
	`, lightPrimary, lightSecondary, darkPrimary, darkSecondary)
	if err != nil {
		return nil, err
	}
	return s.GetUIBranding(ctx)
}

// SetUIBrandingIcon stores or replaces the console header icon blob.
func (s *Store) SetUIBrandingIcon(ctx context.Context, data []byte, mime string) (*UIBranding, error) {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ui_branding (id, icon_data, icon_mime, updated_at)
		VALUES (1, $1, $2, NOW())
		ON CONFLICT (id) DO UPDATE SET
			icon_data = EXCLUDED.icon_data,
			icon_mime = EXCLUDED.icon_mime,
			updated_at = NOW()
	`, data, mime)
	if err != nil {
		return nil, err
	}
	return s.GetUIBranding(ctx)
}

// ClearUIBrandingIcon deletes the uploaded console header icon.
func (s *Store) ClearUIBrandingIcon(ctx context.Context) (*UIBranding, error) {
	_, err := s.pool.Exec(ctx, `
		UPDATE ui_branding SET icon_data = NULL, icon_mime = '', updated_at = NOW() WHERE id = 1
	`)
	if err != nil {
		return nil, err
	}
	return s.GetUIBranding(ctx)
}

// GetUIBrandingIcon fetches the raw header icon bytes and MIME type.
func (s *Store) GetUIBrandingIcon(ctx context.Context) (*BrandingAsset, error) {
	var a BrandingAsset
	err := s.pool.QueryRow(ctx, `
		SELECT icon_data, icon_mime, updated_at
		FROM ui_branding
		WHERE id = 1 AND icon_data IS NOT NULL AND octet_length(icon_data) > 0
	`).Scan(&a.Data, &a.MIME, &a.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &a, nil
}

// SetUIBrandingFavicon stores or replaces the browser tab favicon blob.
func (s *Store) SetUIBrandingFavicon(ctx context.Context, data []byte, mime string) (*UIBranding, error) {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO ui_branding (id, favicon_data, favicon_mime, updated_at)
		VALUES (1, $1, $2, NOW())
		ON CONFLICT (id) DO UPDATE SET
			favicon_data = EXCLUDED.favicon_data,
			favicon_mime = EXCLUDED.favicon_mime,
			updated_at = NOW()
	`, data, mime)
	if err != nil {
		return nil, err
	}
	return s.GetUIBranding(ctx)
}

// ClearUIBrandingFavicon deletes the uploaded favicon.
func (s *Store) ClearUIBrandingFavicon(ctx context.Context) (*UIBranding, error) {
	_, err := s.pool.Exec(ctx, `
		UPDATE ui_branding SET favicon_data = NULL, favicon_mime = '', updated_at = NOW() WHERE id = 1
	`)
	if err != nil {
		return nil, err
	}
	return s.GetUIBranding(ctx)
}

// GetUIBrandingFavicon fetches the raw favicon bytes and MIME type.
func (s *Store) GetUIBrandingFavicon(ctx context.Context) (*BrandingAsset, error) {
	var a BrandingAsset
	err := s.pool.QueryRow(ctx, `
		SELECT favicon_data, favicon_mime, updated_at
		FROM ui_branding
		WHERE id = 1 AND favicon_data IS NOT NULL AND octet_length(favicon_data) > 0
	`).Scan(&a.Data, &a.MIME, &a.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &a, nil
}
