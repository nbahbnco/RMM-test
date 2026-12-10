package auth

import (
	"context"
	"fmt"
)

// ProviderProbeResult summarizes live OIDC discovery + JWKS reachability checks.
type ProviderProbeResult struct {
	Issuer                string   `json:"issuer"`
	AuthorizationEndpoint string   `json:"authorization_endpoint"`
	TokenEndpoint         string   `json:"token_endpoint"`
	UserinfoEndpoint      string   `json:"userinfo_endpoint,omitempty"`
	JWKSURI               string   `json:"jwks_uri"`
	EndSessionEndpoint    string   `json:"end_session_endpoint,omitempty"`
	SigningAlgsSupported  []string `json:"signing_algs_supported,omitempty"`
	ScopesSupported       []string `json:"scopes_supported,omitempty"`
	JWKSKeyCount          int      `json:"jwks_key_count"`
	JWKSKeyIDs            []string `json:"jwks_key_ids,omitempty"`
}

// ProbeProvider performs a live uncached discovery + JWKS fetch to validate an OIDC provider configuration.
func (c *OIDCClient) ProbeProvider(ctx context.Context, issuerURL string) (*ProviderProbeResult, error) {
	doc, err := c.Discover(ctx, issuerURL, true)
	if err != nil {
		return nil, err
	}
	keys, err := c.getJWKS(ctx, doc.JWKSURI, true)
	if err != nil {
		return nil, fmt.Errorf("discovery succeeded, but JWKS fetch failed: %w", err)
	}
	kids := make([]string, 0, len(keys))
	for _, k := range keys {
		if k.Kid != "" {
			kids = append(kids, k.Kid)
		}
	}
	return &ProviderProbeResult{
		Issuer:                doc.Issuer,
		AuthorizationEndpoint: doc.AuthorizationEndpoint,
		TokenEndpoint:         doc.TokenEndpoint,
		UserinfoEndpoint:      doc.UserinfoEndpoint,
		JWKSURI:               doc.JWKSURI,
		EndSessionEndpoint:    doc.EndSessionEndpoint,
		SigningAlgsSupported:  doc.IDTokenSigningAlgValuesSupported,
		ScopesSupported:       doc.ScopesSupported,
		JWKSKeyCount:          len(keys),
		JWKSKeyIDs:            kids,
	}, nil
}
