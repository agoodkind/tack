package testenv

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	s3types "github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/moby/moby/client"
)

const (
	// objectStoreReadyBucket stores the object a readiness probe writes.
	objectStoreReadyBucket = "tack-testenv-ready"
	// objectStoreProbeTimeout bounds one readiness probe.
	objectStoreProbeTimeout = 30 * time.Second
	// objectStoreBucketBytes is the random size of a bucket name's suffix.
	objectStoreBucketBytes = 8
)

// newObjectStoreClient builds an S3 client signing as the writer identity,
// with the path-style addressing SeaweedFS requires.
func newObjectStoreClient(access ObjectStoreBucket) *s3.Client {
	signer := credentials.NewStaticCredentialsProvider(access.AccessKey, access.SecretKey, "")

	return s3.NewFromConfig(
		aws.Config{
			Region:      access.Region,
			Credentials: signer,
		},
		func(options *s3.Options) {
			options.BaseEndpoint = aws.String(access.Endpoint)
			options.UsePathStyle = true
		},
	)
}

// newObjectStoreBucket creates an empty bucket with a random name on the
// engine in containerName.
func newObjectStoreBucket(ctx context.Context, containerName string) (ObjectStoreBucket, error) {
	cli, err := dockerClient(ctx)
	if err != nil {
		return ObjectStoreBucket{}, err
	}

	defer func() { _ = cli.Close() }()
	access, err := objectStoreAccess(ctx, cli, containerName)
	if err != nil {
		return ObjectStoreBucket{}, err
	}

	suffix, err := randomHex(ctx, objectStoreBucketBytes)
	if err != nil {
		return ObjectStoreBucket{}, err
	}

	access.Bucket = "tack-test-" + suffix
	if err := createObjectStoreBucket(
		ctx,
		newObjectStoreClient(access),
		access.Bucket,
	); err != nil {
		slog.ErrorContext(ctx, "testenv.objectstore.bucket_failed", slog.String("err", err.Error()))

		return ObjectStoreBucket{}, err
	}

	return access, nil
}

// createObjectStoreBucket creates bucket unless this identity already owns
// it. The caller logs failures, including expected failures during
// readiness probes.
func createObjectStoreBucket(ctx context.Context, s3Client *s3.Client, bucket string) error {
	_, err := s3Client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: aws.String(bucket)})
	var owned *s3types.BucketAlreadyOwnedByYou
	if err == nil || errors.As(err, &owned) {
		return nil
	}

	return fixtureFailure(
		ctx,
		"createObjectStoreBucket",
		fmt.Errorf("%w %s", errCreateBucket, bucket+": "+err.Error()),
	)
}

// waitForObjectStore polls until the engine accepts a write and returns
// its connection details. HTTP responses alone do not prove readiness
// before the volume server registers.
func waitForObjectStore(
	ctx context.Context,
	cli *client.Client,
	containerName string,
) (ObjectStoreBucket, error) {
	access, err := objectStoreAccess(ctx, cli, containerName)
	if err != nil {
		return ObjectStoreBucket{}, err
	}

	s3Client := newObjectStoreClient(access)

	for {
		lastErr := probeObjectStore(ctx, s3Client)
		if lastErr == nil {
			return access, nil
		}

		if !sleepOrDone(ctx) {
			slog.ErrorContext(
				ctx,
				"testenv.objectstore.not_ready",
				slog.String("err", lastErr.Error()),
			)

			return ObjectStoreBucket{}, fmt.Errorf(
				"the test object store did not store an object before the deadline: %w",
				lastErr,
			)
		}
	}
}

// probeObjectStore attempts one write within a timeout and logs startup
// failures at debug level. waitForObjectStore wraps the last probe error
// when its context ends.
func probeObjectStore(ctx context.Context, s3Client *s3.Client) error {
	probeCtx, cancel := context.WithTimeout(ctx, objectStoreProbeTimeout)
	defer cancel()
	if err := createObjectStoreBucket(probeCtx, s3Client, objectStoreReadyBucket); err != nil {
		slog.DebugContext(ctx, "testenv.objectstore.probe", slog.String("err", err.Error()))

		return err
	}

	_, err := s3Client.PutObject(
		probeCtx,
		&s3.PutObjectInput{
			Bucket: aws.String(objectStoreReadyBucket),
			Key:    aws.String("ready"),
			Body:   bytes.NewReader([]byte("ready")),
		},
	)
	if err != nil {
		slog.DebugContext(ctx, "testenv.objectstore.probe", slog.String("err", err.Error()))

		return fixtureFailure(
			ctx,
			"probeObjectStore",
			fmt.Errorf("%w: %s", errWriteProbe, err.Error()),
		)
	}

	return nil
}
