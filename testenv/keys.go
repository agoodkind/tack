package testenv

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"

	"github.com/moby/moby/client"
)

// objectStoreAccess reads the address and identities from a running or
// stopped container. Other processes can use these details without
// starting the engine.
func objectStoreAccess(
	ctx context.Context,
	cli *client.Client,
	containerName string,
) (ObjectStoreBucket, error) {
	address, err := containerAddress(ctx, cli, containerName)
	if err != nil {
		return ObjectStoreBucket{}, err
	}

	contents, err := readContainerFile(ctx, cli, containerName, objectStoreConfigPath)
	if err != nil {
		return ObjectStoreBucket{}, err
	}

	var identities objectStoreConfig
	if err := json.Unmarshal(contents, &identities); err != nil {
		slog.ErrorContext(ctx, "testenv.objectstore.config_failed", slog.String("err", err.Error()))

		return ObjectStoreBucket{}, fmt.Errorf(
			"parse %s in %s: %w",
			objectStoreConfigPath,
			containerName,
			err,
		)
	}

	access := ObjectStoreBucket{
		Endpoint:          "http://" + net.JoinHostPort(address, objectStorePort),
		Region:            objectStoreRegion,
		Bucket:            "",
		AccessKey:         "",
		SecretKey:         "",
		ReadOnlyAccessKey: "",
		ReadOnlySecretKey: "",
		Container:         containerName,
	}
	writer, writerFound := identityCredential(identities, objectStoreWriterName)
	reader, readerFound := identityCredential(identities, objectStoreReaderName)
	if !writerFound || !readerFound {
		return ObjectStoreBucket{}, fmt.Errorf(
			"%s in %s %w",
			objectStoreConfigPath,
			containerName,
			errLacksTheTestenvIdentities,
		)
	}

	access.AccessKey, access.SecretKey = writer.AccessKey, writer.SecretKey
	access.ReadOnlyAccessKey, access.ReadOnlySecretKey = reader.AccessKey, reader.SecretKey

	return access, nil
}

// identityCredential returns the one key pair of the identity called name.
func identityCredential(identities objectStoreConfig, name string) (objectStoreCredential, bool) {
	for _, identity := range identities.Identities {
		if identity.Name == name && len(identity.Credentials) == 1 {
			return identity.Credentials[0], true
		}
	}

	return objectStoreCredential{AccessKey: "", SecretKey: ""}, false
}
