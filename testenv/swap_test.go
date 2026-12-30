//go:build darwin && integration && macrunnerfixture

package testenv_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"

	"github.com/moby/moby/api/types/container"
)

func macReplaceTemporaryMount(request *http.Request, name string) error {
	contents, err := io.ReadAll(request.Body)
	if err != nil {
		return err
	}
	var configuration struct {
		HostConfig container.HostConfig `json:"HostConfig"`
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(contents, &raw); err != nil {
		return err
	}
	if err := json.Unmarshal(contents, &configuration); err != nil {
		return err
	}
	found := false
	for index := range configuration.HostConfig.Mounts {
		point := &configuration.HostConfig.Mounts[index]
		if point.Target == "/tmp/tack-test" {
			point.Source = name
			found = true
		}
	}
	if !found {
		return io.ErrUnexpectedEOF
	}
	hostConfig, err := json.Marshal(configuration.HostConfig)
	if err != nil {
		return err
	}
	raw["HostConfig"] = hostConfig
	contents, err = json.Marshal(raw)
	if err != nil {
		return err
	}
	request.Body = io.NopCloser(bytes.NewReader(contents))
	request.ContentLength = int64(len(contents))
	return nil
}
