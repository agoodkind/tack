package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/mark3labs/mcp-go/v2/mcp"
	"goodkind.io/tack/core/audit"
	"goodkind.io/tack/core/domain"
	"goodkind.io/tack/core/telemetry"
)

// maxSuccessTextBytes bounds every tool response. List pages stop adding
// rows before this size so their Next cursor line survives; capText is the
// final guard for single-node output, where one oversized property would
// otherwise flood an agent's context.
const maxSuccessTextBytes = 32 * 1024

const truncationNotice = "\n\nOutput truncated at 32 KB. Narrow the request, lower `limit`, or " +
	"use `cursor`."

func capText(text string) string {
	if len(text) <= maxSuccessTextBytes {
		return text
	}

	cut := strings.LastIndexByte(text[:maxSuccessTextBytes], '\n')
	if cut <= 0 {
		cut = maxSuccessTextBytes
	}

	return text[:cut] + truncationNotice
}

func successText(body, instruction string) *mcp.CallToolResult {
	text := body
	if instruction != "" {
		if text != "" && text[len(text)-1] != '\n' {
			text += "\n"
		}

		text += "\nNext step: " + instruction
	}

	text = capText(text)

	return &mcp.CallToolResult{
		Content: []mcp.Content{mcp.TextContent{Type: textContent, Text: text}},
	}
}

const defaultRecoverableNextStep = "Fix the request and retry once."

func recoverableError(instruction string) *mcp.CallToolResult {
	return recoverableErrorWithNextStep(instruction, defaultRecoverableNextStep)
}

func recoverableErrorWithNextStep(problem, nextStep string) *mcp.CallToolResult {
	text := fmt.Sprintf(
		"#### Request could not be completed\n\n- Problem: %s\n\nNext step: %s",
		problem,
		nextStep,
	)

	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{mcp.TextContent{Type: textContent, Text: text}},
	}
}

// permissionDenied is the fail-closed result the tool wrapper returns when
// a handler produced data without passing a membership check.
func permissionDenied(ctx context.Context) *mcp.CallToolResult {
	noteOutcome(
		ctx,
		audit.OutcomeRefused,
		"permission_denied",
		"the tool result did not pass a membership check",
	)

	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			mcp.TextContent{
				Type: textContent,
				Text: "#### Permission denied\n\nThe caller does not belong to the org that owns this data." +
					"\n\nNext step: Yield to the user.",
			},
		},
	}
}

func unexpectedError(ctx context.Context, err error) *mcp.CallToolResult {
	telemetry.L(ctx).Error("mcp.tool.unexpected_error", "err", err)
	noteOutcome(
		ctx,
		audit.OutcomeFailed,
		"unexpected_error",
		"the server could not complete the tool call",
	)

	return &mcp.CallToolResult{
		IsError: true,
		Content: []mcp.Content{
			mcp.TextContent{
				Type: textContent,
				Text: "#### Unexpected server error\n\nThe server could not complete the " +
					"request safely.\n\nNext step: Yield to the user.",
			},
		},
	}
}

// classifyError returns the tool response for err and records its typed
// refusal code for the request's audit events.
func classifyError(ctx context.Context, err error) *mcp.CallToolResult {
	noteRefusal(ctx, err)
	switch {
	case errors.Is(err, domain.ErrNotFound):
		return recoverableError(
			err.Error() +
				". Check tack_list_workspaces for workspace_reference, " +
				"tack_describe_workspace for scope references, and list calls for node " +
				"references.",
		)
	case errors.Is(err, domain.ErrInvalidArgument):
		return recoverableError(err.Error() + ". Fix the parameter value and retry.")
	case errors.Is(err, domain.ErrAlreadyExists):
		return recoverableError(
			err.Error() + ". Use a different name or update the existing entity.",
		)
	case errors.Is(err, domain.ErrConflict):
		return recoverableError(err.Error() + ". Re-read the current entity before retrying.")
	case errors.Is(err, domain.ErrFailedPrecondition):
		return recoverableError(err.Error() + ". Check the current state before retrying.")
	default:
		return unexpectedError(ctx, err)
	}
}

func markdownResponse(
	ctx context.Context,
	body string,
	instruction string,
	renderErr error,
) *mcp.CallToolResult {
	if renderErr != nil {
		return unexpectedError(ctx, renderErr)
	}

	return successText(body, instruction)
}
