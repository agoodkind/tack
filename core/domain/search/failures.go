package search

import "errors"

var (
	errARestoredReplacementMustRebuildFromFoundationDB = errors.New(
		"a restored replacement must rebuild from FoundationDB",
	)
	errAnActiveSearchPageRequiresPageText = errors.New(
		"an active search page requires page_text",
	)
	errSearchAccessValuesMustBeSorted = errors.New(
		"search access values must be sorted",
	)
	errSearchAccessValuesMustBeUnique = errors.New(
		"search access values must be unique",
	)
	errSearchAccessValuesMustNotBeEmpty = errors.New(
		"search access values must not be empty",
	)
	errSearchAccessVersionsAndKeysMustNotBeEmpty = errors.New(
		"search access versions and keys must not be empty",
	)
	errSearchPageOverlapExceedsTheReservedByteBound = errors.New(
		"search page overlap exceeds the reserved byte bound or does not advance",
	)
)

type validationError string

func (failure validationError) Error() string { return string(failure) }
