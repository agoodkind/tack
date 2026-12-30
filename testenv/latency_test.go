//go:build darwin && integration && macrunnerfixture

package testenv_test

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"strings"
	"sync"

	"github.com/moby/moby/client"
)

func macDelayDiskEvent(
	ctx context.Context,
	source io.ReadCloser,
	destination *io.PipeWriter,
	delayed chan struct{},
	release chan struct{},
	once *sync.Once,
	matcher *macFixtureDiskEvents,
) {
	defer source.Close()
	defer destination.Close()
	scanner := bufio.NewScanner(source)
	for scanner.Scan() {
		line := scanner.Bytes()
		if matcher.matchesCreate(line) {
			once.Do(func() { close(delayed) })
			select {
			case <-release:
			case <-ctx.Done():
				return
			}
		}
		if _, err := destination.Write(append(line, '\n')); err != nil {
			return
		}
	}
}

type macFixtureDiskEvents struct {
	sync.Mutex
	project           string
	runnerID          string
	dataName          string
	imageBeforeHelper bool
	docker            *client.Client
}

func (matcher *macFixtureDiskEvents) matchesCreate(line []byte) bool {
	var event struct {
		Type   string `json:"Type"`
		Action string `json:"Action"`
		Actor  struct {
			ID         string            `json:"ID"`
			Attributes map[string]string `json:"Attributes"`
		} `json:"Actor"`
	}
	if json.Unmarshal(line, &event) != nil || event.Action != "create" {
		return false
	}
	matcher.Lock()
	defer matcher.Unlock()
	if event.Type == "container" &&
		event.Actor.Attributes["com.docker.compose.project"] == matcher.project &&
		event.Actor.Attributes["io.goodkind.tack.mac-runner.native"] == "true" {
		matcher.runnerID = event.Actor.ID
	}
	if event.Type == "container" && matcher.runnerID != "" &&
		event.Actor.Attributes["io.goodkind.tack.testenv.runner"] == matcher.runnerID &&
		strings.HasPrefix(event.Actor.Attributes["name"], "tack-testenv-opensearch-disk-") {
		matcher.dataName = event.Actor.Attributes["name"] + "-data"
	}
	if matcher.imageBeforeHelper && event.Type == "volume" && matcher.runnerID != "" &&
		strings.HasPrefix(event.Actor.ID, "tack-testenv-opensearch-disk-") &&
		strings.HasSuffix(event.Actor.ID, "-image") {
		inspection, err := matcher.docker.VolumeInspect(
			context.Background(),
			event.Actor.ID,
			client.VolumeInspectOptions{},
		)
		if err == nil &&
			inspection.Volume.Labels["io.goodkind.tack.testenv.runner"] == matcher.runnerID {
			matcher.dataName = event.Actor.ID
		}
	}
	return event.Type == "volume" && matcher.dataName != "" && event.Actor.ID == matcher.dataName
}

func (matcher *macFixtureDiskEvents) matchesInspection(path string) bool {
	matcher.Lock()
	defer matcher.Unlock()
	return matcher.dataName != "" && strings.HasSuffix(path, "/volumes/"+matcher.dataName)
}

func (matcher *macFixtureDiskEvents) matchesInventory(path string) bool {
	matcher.Lock()
	defer matcher.Unlock()
	return matcher.dataName != "" && strings.HasSuffix(path, "/volumes")
}
