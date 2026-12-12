package release

import (
	"errors"
	"mime"
	"strings"
)

const (
	ociImageIndexMediaType      = "application/vnd.oci.image.index.v1+json"
	dockerManifestListMediaType = "application/vnd.docker.distribution.manifest.list.v2+json"
	manifestListAcceptHeader    = ociImageIndexMediaType + ", " + dockerManifestListMediaType
	bearerChallengePrefix       = "bearer "
)

type challengeParameter string

const (
	challengeRealm   challengeParameter = "realm"
	challengeService challengeParameter = "service"
	challengeScope   challengeParameter = "scope"
)

var (
	errUnsupportedAuthChallenge = errors.New(
		"registry returned an unsupported authentication challenge",
	)
	errMissingAuthRealm = errors.New("registry authentication challenge omitted realm")
)

type bearerChallenge struct {
	realm   string
	service string
	scope   string
}

func isManifestListMediaType(contentType string) bool {
	mediaType, _, err := mime.ParseMediaType(contentType)
	if err != nil {
		return false
	}

	return mediaType == ociImageIndexMediaType || mediaType == dockerManifestListMediaType
}

func parseBearerChallenge(header string) (bearerChallenge, error) {
	trimmed := strings.TrimSpace(header)
	if len(trimmed) < len(bearerChallengePrefix) ||
		!strings.EqualFold(trimmed[:len(bearerChallengePrefix)], bearerChallengePrefix) {
		return bearerChallenge{}, errUnsupportedAuthChallenge
	}

	remaining := strings.TrimSpace(trimmed[len(bearerChallengePrefix):])

	var challenge bearerChallenge

	for remaining != "" {
		key, value, next, ok := nextChallengeParameter(remaining)
		if !ok {
			return bearerChallenge{}, errUnsupportedAuthChallenge
		}

		switch challengeParameter(strings.ToLower(key)) {
		case challengeRealm:
			challenge.realm = value
		case challengeService:
			challenge.service = value
		case challengeScope:
			challenge.scope = value
		}

		remaining = next
	}

	if challenge.realm == "" {
		return bearerChallenge{}, errMissingAuthRealm
	}

	return challenge, nil
}

func nextChallengeParameter(input string) (string, string, string, bool) {
	trimmed := strings.TrimLeft(input, " ,")
	if trimmed == "" {
		return "", "", "", false
	}

	rawKey, rawRest, found := strings.Cut(trimmed, "=")
	if !found || rawKey == "" {
		return "", "", "", false
	}

	key := strings.TrimSpace(rawKey)
	rest := strings.TrimSpace(rawRest)

	if rest == "" {
		return "", "", "", false
	}

	if rest[0] == '"' {
		return parseQuotedParameterValue(key, rest[1:])
	}

	value, after, hasComma := strings.Cut(rest, ",")
	if !hasComma {
		return key, strings.TrimSpace(value), "", true
	}

	return key, strings.TrimSpace(value), strings.TrimSpace(after), true
}

func parseQuotedParameterValue(key, rest string) (string, string, string, bool) {
	var builder strings.Builder

	escaped := false

	for index := range len(rest) {
		currentByte := rest[index]

		if escaped {
			builder.WriteByte(currentByte)

			escaped = false

			continue
		}

		if currentByte == '\\' {
			escaped = true

			continue
		}

		if currentByte == '"' {
			after := strings.TrimSpace(rest[index+1:])
			after = strings.TrimLeft(after, ",")

			return key, builder.String(), strings.TrimSpace(after), true
		}

		builder.WriteByte(currentByte)
	}

	return "", "", "", false
}
