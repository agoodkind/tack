package config

import (
	"fmt"
)

// validateAdmission enforces the process search slots and requires the
// admission wait to end before the search query deadline.
func (s SearchQuerySettings) validateAdmission() error {
	if s.Concurrency < 1 || s.Concurrency > searchConcurrencyMaximum {
		return validationError(
			fmt.Sprintf(
				"search query concurrency must be between 1 and %d",
				searchConcurrencyMaximum,
			),
		)
	}

	if s.AdmissionWait <= 0 || s.AdmissionWait >= s.RequestDeadline {
		return errSearchAdmissionWaitMustBePositiveAndShorter
	}

	return nil
}
