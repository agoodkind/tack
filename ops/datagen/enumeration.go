package datagen

import (
	"context"
)

func discoverSoakProjects(
	ctx context.Context,
	session *runSession,
) ([]*soakProject, bool, error) {
	var projects []*soakProject
	complete := true
	for workspaceIndex, workspace := range session.identities.Workspaces {
		workspaceProjects, err := discoverWorkspaceProjects(ctx, session, workspace, workspaceIndex)
		if err != nil {
			return nil, false, err
		}
		if len(workspaceProjects) == 0 {
			complete = false
		}
		projects = append(projects, workspaceProjects...)
	}
	return projects, complete, nil
}

func discoverWorkspaceProjects(
	ctx context.Context,
	session *runSession,
	workspace WorkspaceIdentity,
	workspaceIndex int,
) ([]*soakProject, error) {
	actor := workspace.Actors[0]
	projectList, err := session.driver.Call(
		ctx,
		actor.Token,
		"tack_list_projects",
		ToolArguments{WorkspaceReference: workspace.Slug},
	)
	if err != nil {
		loggedDiscoveryListSkip(ctx, "project", workspace.Slug, err)
		return nil, nil
	}
	labels, err := discoverLabels(ctx, session, workspace, workspaceIndex)
	if err != nil {
		return nil, err
	}
	var projects []*soakProject
	for projectOffset, item := range projectList.collectionItems() {
		definition := seededProjectDefinition(session, workspace, workspaceIndex, projectOffset)
		projectIndex := workspaceIndex*session.scale.ProjectsPerWorkspace + projectOffset
		project, err := discoverProject(
			ctx,
			session,
			workspace,
			item,
			labels,
			projectIndex,
			&definition,
		)
		if err != nil {
			return nil, err
		}
		if project == nil {
			continue
		}
		if len(project.States) == 0 || len(project.Issues) == 0 {
			logIncompleteProjectSkip(ctx, item, len(project.States), len(project.Issues))
			continue
		}
		projects = append(projects, project)
	}
	return projects, nil
}
