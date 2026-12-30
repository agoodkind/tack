package testenv

import (
	"context"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// startMember starts one planned member with the stack file's image, heap,
// roles, and file limit. Every member's seed list includes every planned
// member, and a restarted member probes each of them. Only the first
// planned member sets cluster.initial_cluster_manager_nodes; a later
// member discovers the running cluster.
func (c *OpenSearchCluster) startMember(
	ctx context.Context,
	cli *client.Client,
	member string,
) error {
	image, err := serviceImage(ctx, openSearchService)
	if err != nil {
		return err
	}

	certificate, err := c.authority.issue(ctx, clusterNodeCommonName, []string{member, c.name})
	if err != nil {
		return err
	}

	env := []string{
		"OPENSEARCH_JAVA_OPTS=" + openSearchJavaOptions,
		"DISABLE_INSTALL_DEMO_CONFIG=true",
		"node.roles=cluster_manager,data,ingest,ml",
		"cluster.name=" + c.name,
		"node.name=" + member,
		"discovery.seed_hosts=" + strings.Join(c.planned, ","),
	}
	if member == c.planned[0] {
		env = append(env, "cluster.initial_cluster_manager_nodes="+member)
	}

	files := map[string][]byte{openSearchConfigDir + "/opensearch.yml": []byte(clusterMemberConfig)}
	files[openSearchConfigDir+"/opensearch-security/internal_users.yml"] = c.users
	files[openSearchConfigDir+"/certs/ca.pem"] = c.authority.pem
	files[openSearchConfigDir+"/certs/node.pem"] = certificate.certificate
	files[openSearchConfigDir+"/certs/node-key.pem"] = certificate.key
	limit := &container.Ulimit{Name: "nofile", Soft: openSearchFileLimit, Hard: openSearchFileLimit}
	resources := container.Resources{
		Memory:  openSearchMemoryBytes,
		Ulimits: []*container.Ulimit{limit},
	}

	return startClusterContainer(
		ctx,
		cli,
		clusterContainer{
			name:      member,
			image:     image,
			cmd:       nil,
			env:       env,
			files:     files,
			owner:     openSearchOwner,
			resources: resources,
		},
	)
}

// memberFixture returns the cluster credentials with member's own
// endpoint, for a health request that bypasses the proxy.
func (c *OpenSearchCluster) memberFixture(member string) OpenSearchFixture {
	pass := c.Fixture.Password

	return OpenSearchFixture{
		Endpoint:  c.MemberEndpoint(member),
		CA:        c.Fixture.CA,
		Username:  c.Fixture.Username,
		Password:  pass,
		Container: member,
	}
}
