package testenv

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"

	"github.com/moby/moby/client"
)

// start plans the member and proxy names, creates the CA and the admin
// login, starts the first member and the proxy, and checks health through
// the proxy.
func (c *OpenSearchCluster) start(ctx context.Context, cli *client.Client, planned int) error {
	if planned < 1 {
		return fixtureFailure(
			ctx,
			"start",
			fmt.Errorf("%w %d", errAnOpenSearchClusterNeedsAtLeastOnePlannedMember, planned),
		)
	}

	if err := ensureNetwork(ctx, cli); err != nil {
		return err
	}

	if err := joinNetworkWhenContainerized(ctx, cli); err != nil {
		return err
	}

	suffix, err := randomHex(ctx, nameSuffixBytes)
	if err != nil {
		return err
	}

	c.name = "tack-testenv-search-" + strconv.Itoa(os.Getpid()) + "-" + suffix

	for number := 1; number <= planned; number++ {
		c.planned = append(c.planned, c.name+"-"+strconv.Itoa(number))
	}

	c.proxy = c.name + "-proxy"
	if c.authority, err = newClusterAuthority(ctx); err != nil {
		return err
	}

	pass, err := randomHex(ctx, passwordBytes)
	if err != nil {
		return err
	}

	if c.users, err = openSearchInternalUsers(ctx, openSearchAdminUser, pass); err != nil {
		return err
	}

	c.Fixture = OpenSearchFixture{
		Endpoint:  c.MemberEndpoint(c.proxy),
		CA:        string(c.authority.pem),
		Username:  openSearchAdminUser,
		Password:  pass,
		Container: c.proxy,
	}
	if _, err := c.join(ctx, cli); err != nil {
		return err
	}

	if err := c.startProxy(ctx, cli); err != nil {
		return err
	}

	if err := c.waitForProxy(ctx); err != nil {
		return err
	}

	slog.InfoContext(
		ctx,
		"testenv.cluster.started",
		slog.String("cluster", c.name),
		slog.Int("planned", planned),
	)

	return waitForOpenSearchHealth(ctx, c.Fixture)
}

// join starts the next planned member and waits until it answers an
// authenticated health request. A member answers only after it joins the
// cluster.
func (c *OpenSearchCluster) join(ctx context.Context, cli *client.Client) (string, error) {
	if len(c.members) == len(c.planned) {
		return "", fixtureFailure(
			ctx,
			"join",
			fmt.Errorf(
				"cluster %s already runs all %d %w",
				c.name,
				len(c.planned),
				errPlannedMembers,
			),
		)
	}

	member := c.planned[len(c.members)]
	if err := c.startMember(ctx, cli, member); err != nil {
		return "", err
	}

	c.members = append(c.members, member)

	return member, waitForOpenSearchHealth(ctx, c.memberFixture(member))
}
