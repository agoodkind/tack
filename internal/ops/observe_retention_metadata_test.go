//go:build integration

package ops_test

import (
	"context"
	"strings"
	"sync"
	"testing"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"goodkind.io/tack/core/config"
)

type retentionMetadataReport struct {
	URLCommands int
	Problems    []string
	Containers  []string
}

func observeRetentionMetadata(t *testing.T, cfg *config.Config) func() retentionMetadataReport {
	t.Helper()
	cli, err := client.New(client.FromEnv)
	if err != nil {
		t.Fatal("create the synthetic retention metadata observer")
	}
	ctx, cancel := context.WithCancel(t.Context())
	events := cli.Events(
		ctx,
		client.EventsListOptions{
			Filters: client.Filters{}.Add("type", "container").Add("event", "start"),
		},
	)
	finished := make(chan retentionMetadataReport, 1)
	go func() {
		defer cli.Close()
		report := retentionMetadataReport{URLCommands: 0, Problems: nil, Containers: nil}
		defer func() { finished <- report }()
		for {
			select {
			case <-ctx.Done():
				return
			case err := <-events.Err:
				if ctx.Err() == nil && err != nil {
					report.Problems = append(
						report.Problems,
						"the Docker event observer stopped before verification",
					)
				}
				return
			case event := <-events.Messages:
				if event.Actor.Attributes["image"] != cfg.BackupFDBImage {
					continue
				}
				state, err := cli.ContainerInspect(
					ctx,
					event.Actor.ID,
					client.ContainerInspectOptions{},
				)
				if err != nil {
					if !cerrdefs.IsNotFound(err) && ctx.Err() == nil {
						report.Problems = append(
							report.Problems,
							"inspect a synthetic retention container",
						)
					}
					continue
				}
				owned := false
				for _, bind := range state.Container.HostConfig.Binds {
					owned = owned || strings.HasPrefix(bind, cfg.OpsFDBClusterDir+":")
				}
				if !owned {
					continue
				}
				report.Containers = append(report.Containers, event.Actor.ID)
				if problem := checkRetentionMetadata(
					ctx,
					cli,
					event.Actor.ID,
					cfg,
					state,
				); problem != "" {
					report.Problems = append(report.Problems, problem)
				}
				for _, argument := range state.Container.Config.Cmd {
					if strings.HasPrefix(argument, "blobstore://") {
						report.URLCommands++
					}
				}
			}
		}
	}()
	var once sync.Once
	var report retentionMetadataReport
	stop := func() retentionMetadataReport {
		once.Do(func() {
			cancel()
			report = <-finished
			check, err := client.New(client.FromEnv)
			if err != nil {
				report.Problems = append(
					report.Problems,
					"create the synthetic credential cleanup observer",
				)
				return
			}
			defer check.Close()
			for _, identifier := range report.Containers {
				if _, err := check.ContainerInspect(
					t.Context(),
					identifier,
					client.ContainerInspectOptions{},
				); !cerrdefs.IsNotFound(err) {
					report.Problems = append(
						report.Problems,
						"a retention container and its credential file survived command completion",
					)
				}
			}
		})
		return report
	}
	t.Cleanup(func() { stop() })
	return stop
}
