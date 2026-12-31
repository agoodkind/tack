package schemastatus

import "errors"

type schemastatusError struct{ message string }

func (failure *schemastatusError) Error() string { return failure.message }

var errTheImageEmbedsNoMigration = errors.New("the image embeds no migration")
