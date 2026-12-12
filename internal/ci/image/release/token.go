package release

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
)

const maxTokenResponseBytes = 1 << 20

var (
	errInvalidImageRepository = errors.New(
		"image repository must include registry host and repository path",
	)
	errEmptyRegistryToken = errors.New("registry token endpoint returned an empty token")
	errUntrustedAuthRealm = errors.New(
		"registry authentication realm host does not match registry host",
	)
)

type parsedImageRepository struct {
	baseURL    *url.URL
	repository string
}

type tokenResponse struct {
	Token       string `json:"token"`
	AccessToken string `json:"access_token"`
}

func (c *Client) exchangeBearerToken(
	ctx context.Context,
	registryURL *url.URL,
	wwwAuthenticate string,
) (string, error) {
	challenge, err := parseBearerChallenge(wwwAuthenticate)
	if err != nil {
		slog.Error("release.auth_challenge_invalid", slog.Any("error", err))

		return "", err
	}

	tokenURL, err := buildTokenURL(registryURL, challenge, c.token != "")
	if err != nil {
		return "", err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, tokenURL, http.NoBody)
	if err != nil {
		slog.Error("release.token_request_failed", slog.Any("error", err))

		return "", fmt.Errorf("create registry token request: %w", err)
	}

	if c.token != "" {
		request.SetBasicAuth(c.username, c.token)
	}

	response, err := c.httpClient.Do(request)
	if err != nil {
		slog.Error("release.token_exchange_failed", slog.Any("error", err))

		return "", fmt.Errorf("request registry bearer token: %w", err)
	}

	defer func() { _ = response.Body.Close() }()

	if response.StatusCode != http.StatusOK {
		statusErr := fmt.Errorf(
			"request registry bearer token: %w (%d)",
			errUnexpectedStatus,
			response.StatusCode,
		)
		slog.Error(
			"release.token_exchange_rejected",
			slog.Int("status_code", response.StatusCode),
			slog.Any("error", statusErr),
		)

		return "", statusErr
	}

	var payload tokenResponse

	limitedBody := io.LimitReader(response.Body, maxTokenResponseBytes)

	err = json.NewDecoder(limitedBody).Decode(&payload)
	if err != nil {
		slog.Error("release.token_decode_failed", slog.Any("error", err))

		return "", fmt.Errorf("decode registry token response: %w", err)
	}

	token := payload.Token
	if token == "" {
		token = payload.AccessToken
	}

	if token == "" {
		slog.Error("release.token_empty", slog.Any("error", errEmptyRegistryToken))

		return "", errEmptyRegistryToken
	}

	return token, nil
}

func buildTokenURL(
	registryURL *url.URL,
	challenge bearerChallenge,
	hasCredentials bool,
) (string, error) {
	realmURL, err := url.Parse(challenge.realm)
	if err != nil {
		slog.Error("release.auth_realm_parse_failed", slog.Any("error", err))

		return "", fmt.Errorf("parse registry authentication realm: %w", err)
	}

	if (realmURL.Scheme != "https" && realmURL.Scheme != "http") || realmURL.Host == "" {
		slog.Error("release.auth_realm_invalid", slog.Any("error", errUnsupportedAuthChallenge))

		return "", errUnsupportedAuthChallenge
	}

	if hasCredentials && !strings.EqualFold(realmURL.Host, registryURL.Host) {
		realmErr := fmt.Errorf("%w: %s", errUntrustedAuthRealm, realmURL.Host)
		slog.Error(
			"release.auth_realm_untrusted",
			slog.String("realm_host", realmURL.Host),
			slog.Any("error", realmErr),
		)

		return "", realmErr
	}

	query := realmURL.Query()
	if challenge.service != "" {
		query.Set("service", challenge.service)
	}

	if challenge.scope != "" {
		query.Set("scope", challenge.scope)
	}

	realmURL.RawQuery = query.Encode()

	return realmURL.String(), nil
}

func parseImageRepository(imageRepository string) (parsedImageRepository, error) {
	raw := strings.TrimSpace(imageRepository)
	if raw == "" {
		return parsedImageRepository{}, errInvalidImageRepository
	}

	if !strings.Contains(raw, "://") {
		raw = "https://" + raw
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		slog.Error("release.image_repository_parse_failed", slog.Any("error", err))

		return parsedImageRepository{}, fmt.Errorf("%w: %w", errInvalidImageRepository, err)
	}

	repository := strings.TrimPrefix(parsed.Path, "/")
	if (parsed.Scheme != "https" && parsed.Scheme != "http") ||
		parsed.Host == "" ||
		repository == "" ||
		strings.HasSuffix(repository, "/") ||
		parsed.RawQuery != "" ||
		parsed.Fragment != "" {
		return parsedImageRepository{}, errInvalidImageRepository
	}

	baseURL := &url.URL{
		Scheme: parsed.Scheme,
		Host:   parsed.Host,
	}

	return parsedImageRepository{
		baseURL:    baseURL,
		repository: repository,
	}, nil
}
