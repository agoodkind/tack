package datagen

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/google/uuid"
)

// createCorpus writes every case node and creates one project through the
// public MCP create tool.
func (r searchRun) createCorpus(ctx context.Context, workspace WorkspaceIdentity) (
	searchCorpus,
	error,
) {
	corpus := searchCorpus{
		semantic:     make(map[string]uuid.UUID),
		continuation: make([]uuid.UUID, 0, searchContinuationNodes+1),
	}
	var err error
	for _, pair := range r.phrases.Semantic {
		if corpus.semantic[pair.Query], err = r.fixture.put(
			ctx,
			pair.Text,
			pair.Text,
			"",
		); err != nil {
			return corpus, err
		}
	}
	for _, distractor := range r.phrases.Distractors {
		if _, err := r.fixture.put(ctx, distractor, distractor, ""); err != nil {
			return corpus, err
		}
	}
	filler := strings.Repeat(r.phrases.Filler, searchFillerRepeats)
	cases := []struct {
		target             *uuid.UUID
		name, value, other string
	}{
		{&corpus.finalPage, "final page case", filler + r.phrases.FinalPage, ""},
		{&corpus.excluded, "excluded case", r.phrases.ExcludedVisible, r.phrases.Excluded},
		{&corpus.edited, "edit case", r.phrases.EditBefore, ""},
		{&corpus.deleted, "deletion case", r.phrases.Deleted, ""},
	}
	for _, item := range cases {
		if *item.target, err = r.fixture.put(ctx, item.name, item.value, item.other); err != nil {
			return corpus, err
		}
	}
	heavy := strings.Repeat(r.phrases.Continuation+" ", searchFillerRepeats)
	for number := range searchContinuationNodes + 1 {
		value := r.phrases.Continuation
		if number == searchContinuationNodes {
			value = heavy
		}
		nodeID, putErr := r.fixture.put(ctx, "continuation case "+strconv.Itoa(number), value, "")
		if putErr != nil {
			return corpus, putErr
		}
		corpus.continuation = append(corpus.continuation, nodeID)
	}
	corpus.throughMCP, err = r.createProject(ctx, workspace)
	return corpus, err
}

// createProject creates one project through tack_create_project and returns
// its node ID.
func (r searchRun) createProject(ctx context.Context, workspace WorkspaceIdentity) (
	uuid.UUID,
	error,
) {
	properties := newProperties()
	properties["identifier"] = json.RawMessage(strconv.Quote(strings.ToUpper(opaqueKey("q"))))
	result, err := r.driver.Call(
		ctx,
		r.token,
		"tack_create_project",
		ToolArguments{
			WorkspaceReference: workspace.Slug,
			ProjectReference:   "",
			IssueReference:     "",
			Name:               r.phrases.CreatedThroughMCP,
			Properties:         properties,
			NodeID:             "",
			Query:              "",
			NodeType:           "",
			Direction:          "",
			SourceID:           "",
			RelationType:       "",
			TargetID:           "",
		},
	)
	if err != nil {
		return uuid.Nil, loggedError(ctx, "qa datagen: create search project", err)
	}
	projectID, err := uuid.Parse(result.RawID())
	if err != nil {
		return uuid.Nil, loggedError(
			ctx,
			"qa datagen: parse search project id",
			fmt.Errorf("%q: %w", result.RawID(), err),
		)
	}
	r.fixture.titles.Add(result.SearchItem(), projectID)
	return projectID, nil
}
