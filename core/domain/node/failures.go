package node

import "errors"

var (
	errItemsSearchRuleRequiresOneNestedItemRule = errors.New(
		"items search rule requires one nested item rule",
	)
	errLabelsSearchRuleContainsAnEmptyKeyOrValue = errors.New(
		"labels search rule contains an empty key or value",
	)
	errLabelsSearchRuleRequiresALabelMap = errors.New(
		"labels search rule requires a label map",
	)
	errNoTextLeftForFinalPart         = errors.New("no text left for final part")
	errNodeTypePartNodeTypeKeyIsEmpty = errors.New(
		"node type part: node type key is empty",
	)
	errObjectSearchRuleFieldKeyIsEmpty = errors.New(
		"object search rule field key is empty",
	)
	errObjectSearchRuleRequiresFieldsAndNoItemsOrLabels = errors.New(
		"object search rule requires fields and no items or labels",
	)
	errPropertyHasNoValue                               = errors.New("property has no value")
	errPropertyIsAnEmptyString                          = errors.New("property is an empty string")
	errScalarSearchRuleCannotIncludeFieldsItemsOrLabels = errors.New(
		"scalar search rule cannot include fields, items, or labels",
	)
	errSearchProjectionOrderMustNotBeNegative = errors.New(
		"search projection order must not be negative",
	)
)

type validationError string

func (failure validationError) Error() string { return string(failure) }
