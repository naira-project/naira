package keycloak

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/coreos/go-oidc/v3/oidc"
)

// Token types Keycloak writes into the typ claim.
const (
	TypeID     = "ID"
	TypeBearer = "Bearer"
)

// OIDCConfig configures NewOIDCVerifier.
type OIDCConfig struct {
	// JWKSURL serves the realm's signing keys. It may be an in-cluster address
	// that differs from Issuer.
	JWKSURL string
	// Issuer is the required iss claim.
	Issuer string
	// BrowserAudience is the aud an ID token must contain.
	BrowserAudience string
	// APIAudience is the aud an access token must contain.
	APIAudience string
}

type oidcVerifier struct {
	verifier  *oidc.IDTokenVerifier
	audByType map[string]string
}

// NewOIDCVerifier returns a Verifier that accepts RS256 tokens signed by a key
// from cfg.JWKSURL, issued by cfg.Issuer, unexpired, with a non-empty sub, and
// either typ ID with aud cfg.BrowserAudience or typ Bearer with aud
// cfg.APIAudience. Keys are re-fetched when a token names an unknown key ID.
// ctx bounds the key fetches and must outlive the Verifier.
func NewOIDCVerifier(ctx context.Context, cfg OIDCConfig) (Verifier, error) {
	if cfg.JWKSURL == "" || cfg.Issuer == "" || cfg.BrowserAudience == "" || cfg.APIAudience == "" {
		return nil, errors.New("keycloak: JWKSURL, Issuer, BrowserAudience and APIAudience must not be empty")
	}

	keySet := oidc.NewRemoteKeySet(ctx, cfg.JWKSURL)
	return &oidcVerifier{
		// Audience depends on typ, so go-oidc's single client ID check is skipped.
		verifier: oidc.NewVerifier(cfg.Issuer, keySet, &oidc.Config{
			SkipClientIDCheck:    true,
			SupportedSigningAlgs: []string{oidc.RS256},
		}),
		audByType: map[string]string{TypeID: cfg.BrowserAudience, TypeBearer: cfg.APIAudience},
	}, nil
}

func (v *oidcVerifier) Verify(ctx context.Context, rawToken string) (Principal, error) {
	token, err := v.verifier.Verify(ctx, rawToken)
	if err != nil {
		return Principal{}, fmt.Errorf("verifying token: %w", err)
	}

	var claims struct {
		Type              string   `json:"typ"`
		PreferredUsername string   `json:"preferred_username"`
		Email             string   `json:"email"`
		Groups            []string `json:"groups"`
	}
	if err := token.Claims(&claims); err != nil {
		return Principal{}, fmt.Errorf("decoding claims: %w", err)
	}

	audience, ok := v.audByType[claims.Type]
	if !ok {
		return Principal{}, fmt.Errorf("token typ %q is not accepted", claims.Type)
	}
	if !slices.Contains(token.Audience, audience) {
		return Principal{}, fmt.Errorf("token typ %s needs aud %s, got %v", claims.Type, audience, token.Audience)
	}
	if token.Subject == "" {
		return Principal{}, errors.New("token has no sub")
	}

	return Principal{
		Subject:  token.Subject,
		Username: claims.PreferredUsername,
		Email:    claims.Email,
		Groups:   claims.Groups,
	}, nil
}
