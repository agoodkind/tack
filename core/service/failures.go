package service

import "errors"

var (
	errSearchWorkClassWeightsNameAnUnknownClass = errors.New(
		"search work class weights name an unknown class",
	)
	errTheAuthorityHasNoRolloutInProgress = errors.New(
		"the authority has no rollout in progress",
	)
	errTheScanCursorDidNotAdvance = errors.New("the scan cursor did not advance")
)

type validationError string

func (failure validationError) Error() string { return string(failure) }
