package datagen

import (
	"context"

	"github.com/google/uuid"
)

const (
	// searchContinuationNodes exceeds one public page of 25 nodes.
	searchContinuationNodes = 30
	// searchFillerRepeats makes the final-page value and the duplicate-heavy
	// continuation value each longer than one 4,096-byte reader page.
	searchFillerRepeats = 300
)

// searchCorpus is the node identity of every verification case.
type searchCorpus struct {
	semantic     map[string]uuid.UUID
	finalPage    uuid.UUID
	excluded     uuid.UUID
	edited       uuid.UUID
	deleted      uuid.UUID
	continuation []uuid.UUID
	throughMCP   uuid.UUID
}

// verify creates the corpus, waits for each case, applies an edit and a
// deletion, and waits for the changed results.
func (r searchRun) verify(ctx context.Context, workspace WorkspaceIdentity) error {
	corpus, err := r.createCorpus(ctx, workspace)
	if err != nil {
		return err
	}
	for _, pair := range r.phrases.Semantic {
		nodeID := corpus.semantic[pair.Query]
		if err := r.eventually(
			ctx,
			"rank semantic target for "+pair.Query,
			func(ctx context.Context) error {
				return r.ranked(ctx, pair.Query, nodeID)
			},
		); err != nil {
			return err
		}
	}
	checks := []struct {
		description string
		check       func(context.Context) error
	}{
		{
			"find final-page text",
			func(ctx context.Context) error {
				return r.ranked(ctx, r.phrases.FinalPage, corpus.finalPage)
			},
		},
		{
			"find node created through MCP",
			func(ctx context.Context) error {
				return r.includes(ctx, r.phrases.CreatedThroughMCP, corpus.throughMCP)
			},
		},
		{
			"find included text of excluded case",
			func(ctx context.Context) error {
				return r.includes(ctx, r.phrases.ExcludedVisible, corpus.excluded)
			},
		},
		{
			"find text before edit",
			func(ctx context.Context) error {
				return r.includes(ctx, r.phrases.EditBefore, corpus.edited)
			},
		},
		{
			"find node before deletion",
			func(ctx context.Context) error {
				return r.includes(ctx, r.phrases.Deleted, corpus.deleted)
			},
		},
		{
			"traverse every continuation",
			func(ctx context.Context) error {
				return r.includes(ctx, r.phrases.Continuation, corpus.continuation...)
			},
		},
	}
	for _, step := range checks {
		if err := r.eventually(ctx, step.description, step.check); err != nil {
			return err
		}
	}
	if err := r.notIndexed(ctx, r.phrases.Excluded, corpus.excluded); err != nil {
		return loggedError(ctx, "qa datagen: index excluded text", err)
	}
	return r.verifyChanges(ctx, corpus)
}

// verifyChanges replaces a long value with a shorter one and deletes a node.
// It then requires search to return the new text and to omit the old text and
// the deleted node.
func (r searchRun) verifyChanges(ctx context.Context, corpus searchCorpus) error {
	if err := r.fixture.edit(ctx, corpus.edited, r.phrases.EditAfter); err != nil {
		return err
	}
	if err := r.fixture.remove(ctx, corpus.deleted); err != nil {
		return err
	}
	changes := []struct {
		description string
		check       func(context.Context) error
	}{
		{
			"find text after edit",
			func(ctx context.Context) error {
				return r.includes(ctx, r.phrases.EditAfter, corpus.edited)
			},
		},
		{
			"drop text before edit",
			func(ctx context.Context) error {
				return r.excludes(ctx, r.phrases.EditBefore, corpus.edited)
			},
		},
		{
			"drop deleted node",
			func(ctx context.Context) error {
				return r.excludes(ctx, r.phrases.Deleted, corpus.deleted)
			},
		},
	}
	for _, step := range changes {
		if err := r.eventually(ctx, step.description, step.check); err != nil {
			return err
		}
	}
	return nil
}
