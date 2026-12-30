package testenv

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/netip"
)

// provisionObjectStore starts this process's engine with generated
// identities and returns its container name after a successful write. A
// separate sleeping container shares its network stack with the engine and
// reserves its address during outages. Stopped engines refuse connections
// at that reserved address.
func provisionObjectStore(ctx context.Context) (string, error) {
	identities, err := newObjectStoreConfig(ctx)
	if err != nil {
		return "", err
	}

	contents, err := json.Marshal(identities)
	if err != nil {
		slog.ErrorContext(ctx, "testenv.objectstore.config_failed", slog.String("err", err.Error()))

		return "", fmt.Errorf("render the object store identities: %w", err)
	}

	cli, err := dockerClient(ctx)
	if err != nil {
		return "", err
	}

	defer func() { _ = cli.Close() }()
	holder, err := startEngine(
		ctx,
		cli,
		engineSpec{
			kind:       "seaweedfs-address",
			image:      objectStoreImage,
			platform:   nil,
			entrypoint: []string{sleepCommand},
			cmd:        []string{objectStoreHolderSeconds},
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
		return "", err
	}

	started, err := startEngine(
		ctx,
		cli,
		engineSpec{
			kind:      "seaweedfs",
			image:     objectStoreImage,
			platform:  nil,
			cmd:       objectStoreCommand,
			env:       objectStoreEnv,
			files:     map[string][]byte{objectStoreConfigPath: contents},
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
		return "", err
	}

	if _, err := waitForObjectStore(ctx, cli, started.name); err != nil {
		return "", err
	}

	slog.InfoContext(ctx, "testenv.objectstore.ready", slog.String("container", started.name))

	return started.name, nil
}

// newObjectStoreConfig generates an administrator identity and an identity
// that may only read and list.
func newObjectStoreConfig(ctx context.Context) (objectStoreConfig, error) {
	const keyCount = 4
	keys := make([]string, 0, keyCount)

	for range keyCount {
		key, err := randomHex(ctx, objectStoreKeyBytes)
		if err != nil {
			return objectStoreConfig{}, err
		}

		keys = append(keys, key)
	}

	return objectStoreConfig{
		Identities: []objectStoreIdentity{
			{
				Name:        objectStoreWriterName,
				Credentials: []objectStoreCredential{{AccessKey: keys[0], SecretKey: keys[1]}},
				Actions:     []string{"Admin", "Read", "Write", "List"},
			},
			{
				Name:        objectStoreReaderName,
				Credentials: []objectStoreCredential{{AccessKey: keys[2], SecretKey: keys[3]}},
				Actions:     []string{"Read", "List"},
			},
		},
	}, nil
}
