package service

import (
	"context"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"
	"goodkind.io/tack/core/clock"
	"goodkind.io/tack/core/config"
	"goodkind.io/tack/core/domain/node"
	searchdomain "goodkind.io/tack/core/domain/search"
	"goodkind.io/tack/core/searchaccess"
)

// QueryAccessPolicy compiles caller access for one entry point as opaque
// values.
type QueryAccessPolicy interface {
	EntryAuthority(ctx context.Context, entryPointID uuid.UUID) (uuid.UUID, error)
	Query(
		ctx context.Context,
		request searchaccess.AccessRequest,
	) (searchdomain.AccessFilter, error)
}

// ExpiredSessionLister lists sessions past their idle deadline for cleanup.
// It returns the oldest expiry minutes first.
type ExpiredSessionLister interface {
	ExpiredSessions(ctx context.Context, limit int) ([]uuid.UUID, error)
}

// SearchQueryPorts are the production boundaries of public ranked search.
// Versions reads the access version that serves new sessions.
type SearchQueryPorts struct {
	Ranker      searchdomain.Ranker
	Sessions    searchdomain.SessionStore
	Expired     ExpiredSessionLister
	Summaries   searchdomain.SummaryReader
	Access      QueryAccessPolicy
	Versions    searchdomain.AccessStateReader
	Index       searchdomain.ServingIndexReader
	Generations searchdomain.GenerationReader
}

// SearchRequest is one authenticated search call. A zero SessionID opens a
// new session. Otherwise Version is the cursor's session version.
type SearchRequest struct {
	PrincipalID, EntryPointID uuid.UUID
	MemberOrganizations       []uuid.UUID
	Text, NodeType            string
	SessionID                 uuid.UUID
	Version                   uint64
}

// SearchPage is one public response. NextVersion is the cursor version of
// the following page when Complete is false.
type SearchPage struct {
	SessionID   uuid.UUID
	NextVersion uint64
	Results     []node.Summary
	Complete    bool
}

// SearchQueryService runs ranked search over durable sessions. It keeps no
// process-local session state. Each running search stores one value in
// slots.
type SearchQueryService struct {
	ports    SearchQueryPorts
	clock    clock.Clock
	settings config.SearchQuerySettings
	slots    chan struct{}
}

// NewSearchQueryService constructs the public search service and its search
// slots.
//
// The configured concurrency bounds simultaneous requests.
//
//	Concurrency: 4
func NewSearchQueryService(
	ports SearchQueryPorts,
	source clock.Clock,
	settings config.SearchQuerySettings,
) *SearchQueryService {
	return &SearchQueryService{
		ports:    ports,
		clock:    source,
		settings: settings,
		slots:    make(chan struct{}, settings.Concurrency),
	}
}

// Search takes a process search slot, opens a session or continues one,
// then returns one bounded page of currently authorized nodes.
//
// When more results remain, NextVersion identifies the next page in
// the current session.
//
//	SearchPage{NextVersion: 2, Complete: false}
func (s *SearchQueryService) Search(
	ctx context.Context,
	request SearchRequest,
) (SearchPage, error) {
	ctx, cancel := context.WithTimeout(ctx, s.settings.RequestDeadline)
	defer cancel()
	text := strings.TrimSpace(request.Text)
	if text == "" || len(text) > s.settings.MaxQueryBytes || !utf8.ValidString(text) {
		return SearchPage{}, queryFailure(
			ctx,
			"validate query",
			request.SessionID,
			fmt.Errorf(
				"query must contain 1 to %d bytes of UTF-8 text: %w",
				s.settings.MaxQueryBytes,
				searchdomain.ErrInvalidQuery,
			),
		)
	}

	release, err := s.acquireSearchSlot(ctx, request.SessionID)
	if err != nil {
		return SearchPage{}, err
	}
	defer release()
	authority, err := s.ports.Access.EntryAuthority(ctx, request.EntryPointID)
	if err != nil {
		return SearchPage{}, queryFailure(
			ctx,
			"resolve entry point authority",
			request.SessionID,
			err,
		)
	}

	restoreEpoch, err := s.ports.Generations.SearchRestoreEpoch(ctx)
	if err != nil {
		return SearchPage{}, queryFailure(ctx, "read search restore epoch", request.SessionID, err)
	}

	if request.SessionID == uuid.Nil {
		version, versionErr := s.ports.Versions.ActiveAccessVersion(ctx, authority)
		if versionErr != nil {
			return SearchPage{}, queryFailure(
				ctx,
				"read active access version",
				uuid.Nil,
				versionErr,
			)
		}

		filter, compileErr := s.callerAccess(ctx, request, authority, version)
		if compileErr != nil {
			return SearchPage{}, compileErr
		}

		page, openErr := s.open(
			ctx,
			request,
			authority,
			searchdomain.Query{
				Text:       text,
				Index:      "",
				NodeType:   request.NodeType,
				Access:     filter,
				Generation: restoreEpoch,
			},
		)
		s.sweepExpired(ctx)

		return page, openErr
	}

	session, err := s.ports.Sessions.Load(ctx, request.SessionID)
	if err != nil {
		return SearchPage{}, queryFailure(ctx, "load search session", request.SessionID, err)
	}

	filter, err := s.callerAccess(ctx, request, authority, session.Query.Access.Version)
	if err != nil {
		return SearchPage{}, err
	}

	current := searchdomain.Query{
		Text:       text,
		Index:      session.Query.Index,
		NodeType:   request.NodeType,
		Access:     filter,
		Generation: restoreEpoch,
	}

	return s.continueSession(ctx, request, session, authority, current)
}
