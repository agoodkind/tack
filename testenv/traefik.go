package testenv

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

const (
	// traefikImage is the Traefik release that the test cluster runs as the
	// proxy in front of its members.
	traefikImage = "traefik:v3.0.4"
	// traefikDynamicPath is the file the proxy's file provider watches. A
	// rewrite changes the backend list without a proxy restart.
	traefikDynamicPath = "/etc/traefik/dynamic/search.yml"
	traefikCertsDir    = "/etc/traefik/certs"
	// traefikServiceAPI is the Traefik API path of the search service.
	traefikServiceAPI = ":8080/api/http/services/search@file"
	backendUp         = "UP"
	backendDown       = "DOWN"
)

// traefikDynamicFormat terminates client TLS with the proxy certificate
// and establishes TLS connections to each member. It verifies each member
// against the cluster CA under the shared backend name. The health check
// sends an authenticated cluster health request to each member. Traefik
// marks a member that fails the check DOWN and stops routing requests to
// it. Optional fragments add the refused route when refusedPath is not
// empty.
const traefikDynamicFormat = `http:
  routers:
    search:
      entryPoints: [search]
      rule: "PathPrefix(` + "`/`" + `)"
      service: search
      tls: {}
%s  services:
    search:
      loadBalancer:
        serversTransport: search
        healthCheck:
          path: /_cluster/health
          interval: 2s
          timeout: 1s
          headers:
            Authorization: "Basic %s"
        servers:
%s%s  serversTransports:
    search:
      serverName: %s
      rootCAs:
        - ` + traefikCertsDir + `/ca.pem
%stls:
  stores:
    default:
      defaultCertificate:
        certFile: ` + traefikCertsDir + `/proxy.pem
        keyFile: ` + traefikCertsDir + `/proxy-key.pem
`

// traefikService is the part of the Traefik API service record the fixture
// reads: the configured servers and the health status of each.
type traefikService struct {
	LoadBalancer struct {
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
	} `json:"loadBalancer"`
	ServerStatus map[string]string `json:"serverStatus"`
}

// proxyConfig renders the dynamic configuration for every joined member,
// including a stopped member.
func (c *OpenSearchCluster) proxyConfig() []byte {
	var servers strings.Builder

	for _, member := range c.members {
		_, _ = fmt.Fprintf(&servers, "          - url: %s\n", c.MemberEndpoint(member))
	}

	login := base64.StdEncoding.EncodeToString(
		[]byte(c.Fixture.Username + ":" + c.Fixture.Password),
	)
	refusal := c.refusalConfig(servers.String())

	return fmt.Appendf(
		nil,
		traefikDynamicFormat,
		refusal.router,
		login,
		servers.String(),
		refusal.service,
		c.name,
		refusal.transport,
	)
}

// startProxy starts Traefik on the engines' network with a certificate for
// its own container name and the dynamic configuration of the joined
// members.
func (c *OpenSearchCluster) startProxy(ctx context.Context, cli *client.Client) error {
	certificate, err := c.authority.issue(ctx, c.proxy, []string{c.proxy})
	if err != nil {
		return err
	}

	files := map[string][]byte{traefikDynamicPath: c.proxyConfig()}
	files[traefikCertsDir+"/ca.pem"] = c.authority.pem
	files[traefikCertsDir+"/proxy.pem"] = certificate.certificate
	files[traefikCertsDir+"/proxy-key.pem"] = certificate.key
	command := []string{
		"--entryPoints.search.address=:9200",
		"--entryPoints.traefik.address=:8080",
		"--api.insecure=true",
		"--providers.file.directory=/etc/traefik/dynamic",
		"--providers.file.watch=true",
		"--log.level=INFO",
		"--accesslog=true",
		"--accesslog.format=json",
		"--accesslog.filepath=" + traefikAccessPath,
	}

	return startClusterContainer(
		ctx,
		cli,
		clusterContainer{
			name:      c.proxy,
			image:     traefikImage,
			cmd:       command,
			env:       nil,
			files:     files,
			owner:     fileOwner{uid: 0, gid: 0},
			resources: container.Resources{},
		},
	)
}
