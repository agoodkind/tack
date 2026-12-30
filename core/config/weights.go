package config

import (
	"fmt"
	"slices"

	"goodkind.io/tack/core/domain/search"
)

// validateClassWeights requires one weight for each class a search worker
// schedules and rejects every other class name.
func validateClassWeights(weights map[string]int) error {
	classes := search.ScheduledWorkClasses()
	for _, class := range classes {
		weight, exists := weights[string(class)]
		if !exists {
			return validationError(fmt.Sprintf("search work class %q requires a weight", class))
		}

		if weight < 1 || weight > searchClassWeightMax {
			return validationError(
				fmt.Sprintf(
					"search work class %q weight must be between 1 and %d",
					class,
					searchClassWeightMax,
				),
			)
		}
	}

	for class := range weights {
		if !slices.Contains(classes, search.WorkClass(class)) {
			return validationError(
				fmt.Sprintf("search work class %q is not a scheduled class", class),
			)
		}
	}

	return nil
}
