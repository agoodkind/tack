package ops

import (
	"fmt"
	"log/slog"
	"strings"

	"goodkind.io/tack/core/domain"
)

// RepairClassInfo identifies a supported repair class and explains its action.
type RepairClassInfo struct {
	Class       RepairClass
	Description string
}

var repairClassCatalog = []RepairClassInfo{
	{
		Class:       RepairClassReferenceProperty,
		Description: "Repair one UUID reference property from operator-declared source fields and policies.",
	},
	{
		Class:       RepairClassParentReference,
		Description: "Repair a node child_of relationship from operator-declared source fields.",
	},
	{
		Class:       RepairClassPropsTransform,
		Description: "Apply generic property delete, rename, and append-preserve transforms.",
	},
}

// RepairClasses returns the supported repair classes.
//
// Each entry pairs a class with the repair it performs.
//
//	RepairClassInfo{Class: "reference_property"}
func RepairClasses() []RepairClassInfo {
	classes := make([]RepairClassInfo, len(repairClassCatalog))
	copy(classes, repairClassCatalog)

	return classes
}

// DefaultRepairClass returns the default repair class for CLI usage.
//
// Commands use this class when the operator omits a selection.
//
//	"reference_property"
func DefaultRepairClass() RepairClass {
	return RepairClassReferenceProperty
}

// ParseRepairClass validates one repair class input.
//
// The parser trims surrounding whitespace before checking the catalog.
//
//	"reference_property"
func ParseRepairClass(rawValue string) (RepairClass, error) {
	trimmedValue := strings.TrimSpace(rawValue)
	if trimmedValue == "" {
		failure := fmt.Errorf("repair class is required: %w", domain.ErrInvalidArgument)
		slog.Error("repair.validation_failed", slog.Any("err", failure))

		return "", failure
	}

	repairClass := RepairClass(trimmedValue)

	for _, info := range repairClassCatalog {
		if info.Class == repairClass {
			return repairClass, nil
		}
	}

	failure := fmt.Errorf("repair class %q: %w", trimmedValue, domain.ErrInvalidArgument)
	slog.Error("repair.validation_failed", slog.Any("err", failure))

	return "", failure
}
