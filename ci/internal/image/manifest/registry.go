package manifest

import (
	"context"
	"net/http"
	"os"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/google/go-containerregistry/pkg/v1/remote"

	"goodkind.io/tack/ci/internal/image/release"
)

func registryOptions(ctx context.Context) []remote.Option {
	return remoteOptions(
		ctx,
		nil,
		os.Getenv(release.GitHubActorEnv),
		os.Getenv(release.GitHubAuthEnv),
	)
}

func remoteOptions(
	ctx context.Context,
	transport http.RoundTripper,
	username string,
	token string,
) []remote.Option {
	options := []remote.Option{remote.WithContext(ctx)}
	if token != "" {
		options = append(
			options,
			remote.WithAuth(&authn.Basic{
				Username: username,
				Password: token,
			}),
		)
	} else {
		options = append(options, remote.WithAuthFromKeychain(authn.DefaultKeychain))
	}

	if transport != nil {
		options = append(options, remote.WithTransport(transport))
	}

	return options
}
