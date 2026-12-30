package ops

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"

	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/internal/cli"
	"goodkind.io/tack/internal/clispec"
)

// deployReference identifies the Docker Compose deployment.
const deployReference = "docker/compose"

// deployGroup is the parent of the read that checks a deploy. The repository
// build workflow builds the images, and the configs deploy rolls them.
var deployGroup = &clispec.Group{
	Use:    "deploy",
	Short:  "Check the outcome of a deploy on this daemon",
	Long:   "",
	Parent: opsGroup,
}

// deployVerifyInput is the optional explicit image tag, the optional service
// selection, and the optional expected index digests of the checked images.
type deployVerifyInput struct {
	Tag            string `json:"tag"`
	Service        string `json:"service"`
	ServerDigest   string `json:"tack_server_digest"`
	ConsumerDigest string `json:"tack_audit_consumer_digest"`
}

// deployVerifySpec declares `ops deploy verify` as a read of the Docker
// Compose deployment.
func deployVerifySpec() audit.Spec {
	return audit.Spec{
		Verb:  string(audit.VerbOpsDeployVerify),
		Reads: true,
		Class: audit.OperationRead,
		Targets: func(context.Context, json.RawMessage) ([]audit.Target, error) {
			return []audit.Target{externalTarget(deployReference)}, nil
		},
		SafeInput: func(input json.RawMessage) (json.RawMessage, error) { return input, nil },

		Mutates:                    false,
		Atomic:                     false,
		CreatesAuditInfrastructure: false,
	}
}

// deployVerifyCommand checks each selected container and prints its status.
func deployVerifyCommand(factory *cli.Factory) *cobra.Command {
	input := deployVerifyInput{Tag: "", Service: "", ServerDigest: "", ConsumerDigest: ""}
	cmd := &cobra.Command{
		Use:   verifyCommand,
		Short: "Assert the app and audit-consumer containers run the deployed images",
		Long: "Check every app and audit-consumer replica in " +
			"TACK_DEPLOY_COMPOSE_PROJECT using Docker Compose project and service " +
			"labels. Without digest flags, the command compares each replica's image " +
			"digest with the digest the local Docker daemon records for the expected " +
			"image tag. The expected images are tack-server and tack-audit-consumer " +
			"under TACK_DEPLOY_REGISTRY at TACK_IMAGE_TAG; --tag overrides that tag. " +
			"To compare image index digests, supply --tack-server-digest and " +
			"--tack-audit-consumer-digest together. This mode requires the containerd " +
			"image store and compares each replica's image index descriptor digest " +
			"with the supplied digest for its service. Each digest must use sha256: " +
			"followed by 64 lowercase hexadecimal digits. On a guest that runs only " +
			"the app service, --service app checks only the app replicas and their " +
			"tack-server image. With --service app, the index digest mode takes " +
			"--tack-server-digest alone and refuses --tack-audit-consumer-digest.",
		Args: cobra.NoArgs,
	}
	cmd.Flags().StringVar(&input.Tag, "tag", "", "image tag the containers must run")
	cmd.Flags().StringVar(
		&input.Service,
		"service",
		"",
		"Check only this Docker Compose service. The only accepted value is app. "+
			"Omit the flag to check app and audit-consumer.",
	)
	cmd.Flags().StringVar(
		&input.ServerDigest,
		"tack-server-digest",
		"",
		"Require every app replica to match this image index digest (sha256: "+
			"followed by 64 lowercase hexadecimal digits).",
	)
	cmd.Flags().StringVar(
		&input.ConsumerDigest,
		"tack-audit-consumer-digest",
		"",
		"Require every audit-consumer replica to match this image index digest "+
			"(sha256: followed by 64 lowercase hexadecimal digits).",
	)
	encodeInput := func() (json.RawMessage, error) {
		encoded, err := json.Marshal(input)
		if err != nil {
			slog.Error("ops.deploy.verify.input_encode_failed", slog.String("err", err.Error()))

			return nil, fmt.Errorf("ops deploy verify: encode the command input: %w", err)
		}

		return encoded, nil
	}
	clispec.AttachRead(
		cmd,
		factory,
		deployVerifySpec(),
		encodeInput,
		func(ctx context.Context) (audit.OperatorReadOutput, error) {
			services, err := parseDeployVerifyServices(ctx, input.Service)
			if err != nil {
				return audit.OperatorReadOutput{}, err
			}

			digests, err := parseDeployIndexDigests(
				ctx,
				input.ServerDigest,
				input.ConsumerDigest,
				services,
			)
			if err != nil {
				return audit.OperatorReadOutput{}, err
			}

			return runDeployVerify(ctx, factory.Cfg, input.Tag, services, digests)
		},
	)

	return cmd
}
