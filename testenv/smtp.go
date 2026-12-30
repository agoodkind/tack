package testenv

import (
	"context"
	"net/netip"
)

// provisionMailpit starts the engine and returns the fixture once the HTTP
// API reports ready. A holder container that only sleeps starts first. The
// SMTP certificate is issued for the holder's container name. The engine
// then starts in the holder's network stack.
func provisionMailpit(ctx context.Context) (MailpitFixture, error) {
	cli, err := dockerClient(ctx)
	if err != nil {
		return MailpitFixture{}, err
	}

	defer func() { _ = cli.Close() }()
	holder, err := startEngine(
		ctx,
		cli,
		engineSpec{
			kind:       "mailpit-address",
			image:      mailpitImage,
			platform:   nil,
			entrypoint: []string{sleepCommand},
			cmd:        []string{mailpitHolderSeconds},
			env:        nil,

			files:         nil,
			networkOf:     "",
			name:          "",
			healthcheck:   nil,
			attachNetwork: "",
			ipv4Address:   netip.Addr{},
			extraHosts:    nil,
			privileged:    false,
			tmpfs:         nil,
		},
	)
	if err != nil {
		return MailpitFixture{}, err
	}

	authority, err := newClusterAuthority(ctx)
	if err != nil {
		return MailpitFixture{}, err
	}

	certificate, err := authority.issue(ctx, holder.name, []string{holder.name, holder.address})
	if err != nil {
		return MailpitFixture{}, err
	}

	started, err := startEngine(
		ctx,
		cli,
		engineSpec{
			kind:     "mailpit",
			image:    mailpitImage,
			platform: nil,
			cmd:      nil,
			env:      mailpitEnvironment,
			files: map[string][]byte{
				mailpitCertificatePath: certificate.certificate,
				mailpitKeyPath:         certificate.key,
			},
			networkOf: holder.name,

			entrypoint:    nil,
			name:          "",
			healthcheck:   nil,
			attachNetwork: "",
			ipv4Address:   netip.Addr{},
			extraHosts:    nil,
			privileged:    false,
			tmpfs:         nil,
		},
	)
	if err != nil {
		return MailpitFixture{}, err
	}

	return prepareMailpitClient(ctx, cli, holder, started, authority.pem)
}
