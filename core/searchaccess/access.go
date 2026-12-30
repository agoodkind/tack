// Package searchaccess compiles policy decisions into opaque OpenSearch
// values.
package searchaccess

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"

	"github.com/google/uuid"
	"goodkind.io/tack/core/domain/node"
	"goodkind.io/tack/core/telemetry"
)

// StableVersion is the organization-scope policy version every node starts
// with before a policy rollout records another write version.
const StableVersion = "org-scope-v1"

// RotatedVersion is the organization-scope policy under a rotated key
// namespace. An access rollout to it replaces every indexed and caller key
// without changing the access decision.
const RotatedVersion = "org-scope-v2"

// IndexAccessRequest identifies the policy version and source resource being
// indexed.
type IndexAccessRequest struct {
	Version                    string
	OrganizationID, ResourceID uuid.UUID
	Generation                 int64
}

// AccessRequest identifies the caller, the organizations the caller belongs
// to, and the entry point one query searches under.
type AccessRequest struct {
	Version                                string
	PrincipalID, AuthorityID, EntryPointID uuid.UUID
	MemberOrganizations                    []uuid.UUID
}

// Compiler compiles one opaque policy version. Its Dependents method reads
// one bounded page of the resources that derive their access from a resource
// under this policy. The page starts after an opaque cursor. EntryAuthority
// returns the permission authority of an entry point, and Query returns the
// opaque caller keys of one query. GrantKey encodes the key of one resolved
// organization and entry-point grant.
type Compiler interface {
	Version() string
	Index(ctx context.Context, request IndexAccessRequest) (node.SearchAccess, error)
	GrantKey(orgID, entryPointID uuid.UUID) (string, error)
	Dependents(
		ctx context.Context,
		orgID uuid.UUID,
		resourceID uuid.UUID,
		cursor string,
		limit int,
	) (node.IDPage, error)
	EntryAuthority(ctx context.Context, entryPointID uuid.UUID) (uuid.UUID, error)
	Query(ctx context.Context, request AccessRequest) ([]string, error)
}

// PolicySet dispatches policy compilation by its explicit version.
type PolicySet struct {
	compilers map[string]*OrgScopeCompiler
}

// NewPolicySet registers the production organization-scope policy under
// both of its key namespaces.
//
// A caller can select a registered policy by version.
//
//	["org-scope-v1", "org-scope-v2"]
func NewPolicySet(
	reader node.Reader,
	types TypeReader,
	relationships RelationshipReader,
) *PolicySet {
	versions := []string{StableVersion, RotatedVersion}
	compilers := make(map[string]*OrgScopeCompiler, len(versions))

	for _, version := range versions {
		compilers[version] = NewOrgScopeCompiler(version, reader, types, relationships)
	}

	return &PolicySet{compilers: compilers}
}

// Supports reports whether a compiler is registered for version.
//
// An unknown version fails the lookup.
//
//	false
func (s *PolicySet) Supports(version string) bool {
	_, registered := s.compilers[version]

	return registered
}

// Index returns sorted opaque versions and keys for one resource.
//
// The result orders keys independently of input order.
//
//	["a","b"]
func (s *PolicySet) Index(
	ctx context.Context,
	request IndexAccessRequest,
) (node.SearchAccess, error) {
	compiler, err := s.compiler(ctx, request.Version, request.ResourceID)
	if err != nil {
		return node.SearchAccess{}, err
	}

	access, err := compiler.Index(ctx, request)
	if err != nil {
		if _, ok := errors.AsType[loggedAccessError](err); ok {
			return node.SearchAccess{}, WithContext(
				"compile search access for resource "+request.ResourceID.String(),
				err,
			)
		}

		wrapped := fmt.Errorf("compile search access for resource %s: %w", request.ResourceID, err)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.compile_failed",
			slog.String("err", wrapped.Error()),
			slog.String("resource_id", request.ResourceID.String()),
		)

		return node.SearchAccess{}, loggedAccessError{err: wrapped}
	}

	if len(access.Versions) == 0 || len(access.Keys) == 0 || access.Generation < 0 ||
		!slices.IsSorted(access.Versions) || !slices.IsSorted(access.Keys) ||
		slices.Contains(access.Versions, "") || slices.Contains(access.Keys, "") ||
		len(slices.Compact(slices.Clone(access.Versions))) != len(access.Versions) ||
		len(slices.Compact(slices.Clone(access.Keys))) != len(
			access.Keys,
		) || access.Versions[0] != request.Version {
		wrapped := validationError(
			fmt.Sprintf(
				"validate search access for resource %s: versions and keys must be "+
					"nonempty, unique, sorted, and include the policy version",
				request.ResourceID,
			),
		)
		telemetry.L(ctx).ErrorContext(
			ctx,
			"search.access.invalid",
			slog.String("err", wrapped.Error()),
			slog.String("resource_id", request.ResourceID.String()),
		)

		return node.SearchAccess{}, loggedAccessError{err: wrapped}
	}

	return access, nil
}
