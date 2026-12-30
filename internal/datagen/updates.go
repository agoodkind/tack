package datagen

import (
	"context"
	"fmt"
	"time"
)

func (s *Soak) updateIssue(
	ctx context.Context,
	project *soakProject,
	actor Actor,
	operationIndex int,
) error {
	if len(project.Issues) == 0 {
		return s.churnIssue(ctx, project, actor, operationIndex, true)
	}
	issue := project.Issues[operationIndex/soakOperationKinds%len(project.Issues)]
	properties := soakProperties(s.content, operationIndex)
	_, err := s.driver.Call(
		ctx,
		actor.Token,
		"tack_update_issue",
		ToolArguments{
			WorkspaceReference: project.Workspace.Slug,
			NodeID:             issue.RawID,
			Properties:         properties,
		},
	)
	if err != nil {
		return loggedError(ctx, "qa datagen soak: update issue "+issue.RawID, err)
	}
	s.summary.Updated++
	return nil
}

func (s *Soak) updateContainer(
	ctx context.Context,
	project *soakProject,
	actor Actor,
	nodeType soakNodeType,
	nodes []soakNode,
	operationIndex int,
) error {
	if len(nodes) == 0 {
		return s.churnContainer(
			ctx,
			project,
			actor,
			nodeType,
			containerNodes(project, nodeType),
			operationIndex,
			true,
		)
	}
	target := nodes[operationIndex/soakOperationKinds%len(nodes)]
	properties := soakProperties(s.content, operationIndex)
	if nodeType == soakNodeCycle {
		simulated := s.content.ReferenceTime().Add(time.Duration(operationIndex) * 24 * time.Hour)
		properties.setString("start_date", simulated.Format(time.RFC3339))
		properties.setString("due_date", simulated.Add(14*24*time.Hour).Format(time.RFC3339))
	}
	_, err := s.driver.Call(
		ctx,
		actor.Token,
		"tack_update_"+string(nodeType),
		ToolArguments{
			WorkspaceReference: project.Workspace.Slug,
			NodeID:             target.RawID,
			Properties:         properties,
		},
	)
	if err != nil {
		return loggedError(
			ctx,
			fmt.Sprintf("qa datagen soak: update %s %s", nodeType, target.RawID),
			err,
		)
	}
	s.summary.Updated++
	return nil
}

func soakProperties(content *Content, operationIndex int) NodeProperties {
	properties := newProperties()
	properties.setString("description", content.Paragraph())
	properties.setString("qa_text", content.Comment())
	properties.setInt("qa_number", operationIndex)
	properties.setBool("qa_checkbox", operationIndex%2 == 0)
	properties.setString(
		"qa_select",
		[]string{"planned", "active", "verified"}[operationIndex%3],
	)
	return properties
}

func containerNodes(project *soakProject, nodeType soakNodeType) *[]soakNode {
	switch nodeType {
	case soakNodeEpic:
		return &project.Epics
	case soakNodeCycle:
		return &project.Cycles
	default:
		return &project.Modules
	}
}
