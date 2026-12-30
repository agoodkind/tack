package audit

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"

	"goodkind.io/tack/core/clock"
)

// StepRecorder saves the steps of one external operation in the durable
// outbox. BeginStep saves a step before its effect. FinishStep saves the
// observed result of that step.
type StepRecorder interface {
	BeginStep(ctx context.Context, step Event) error
	FinishStep(ctx context.Context, step Event) error
}

// ExternalStep returns a step event for target with evidence as its Extra.
//
// The StepRecorder adds the actor, identity, operation, and time fields.
//
//	Extra: {"count":1}
func ExternalStep(target Target, evidence json.RawMessage) Event {
	stepTarget := target
	var event Event
	event.Context.Target = &stepTarget
	event.Extra = evidence

	return event
}

// FinishedStep returns step with the outcome and error of details and with
// evidence as its Extra when evidence is not empty.
//
// An empty outcome means completed.
//
//	pending -> terminal
func FinishedStep(step Event, details OutcomeDetails, evidence json.RawMessage) Event {
	finished := step
	finished.Outcome = details.Outcome
	if finished.Outcome == "" {
		finished.Outcome = OutcomeCompleted
	}

	finished.Error = nil
	if finished.Outcome != OutcomeCompleted {
		finished.Error = &EventError{Code: details.FailureCode, Message: details.FailureMessage}
	}

	finished.Context.CommittedSteps = details.CommittedSteps
	if len(evidence) != 0 {
		finished.Extra = evidence
	}

	return finished
}

// stepRecorder saves step events with the actor and operation of parent.
type stepRecorder struct {
	outbox   OutboxWriter
	parent   Event
	mutex    sync.Mutex
	order    []string
	labels   map[string]string
	started  map[string]time.Time
	finished map[string]Outcome
}

func newStepRecorder(outbox OutboxWriter, parent Event) *stepRecorder {
	return &stepRecorder{
		outbox:   outbox,
		parent:   parent,
		mutex:    sync.Mutex{},
		order:    nil,
		labels:   map[string]string{},
		started:  map[string]time.Time{},
		finished: map[string]Outcome{},
	}
}

// BeginStep saves a pending step intent.
//
// When the outbox implements IdempotentOutboxWriter, repeated calls for the
// same target and parent operation ID do not write another intent.
//
//	Effect: The outbox records a pending intent.
func (r *stepRecorder) BeginStep(ctx context.Context, step Event) error {
	if step.Context.Target == nil {
		return externalFailure(
			ctx,
			"record external step",
			r.parent.EventID,
			errStepRequiresATarget,
		)
	}

	now := clock.Now().UTC()
	event, err := r.intentEvent(step, now)
	if err != nil {
		return externalFailure(ctx, "record external step", event.EventID, err)
	}

	if err := writeOnce(ctx, r.outbox, event); err != nil {
		return externalFailure(ctx, "record external step", event.EventID, err)
	}

	r.noteBegun(*step.Context.Target, now)

	return nil
}

// FinishStep saves the terminal result of a step that BeginStep saved in
// this attempt.
//
// The caller must begin the step first.
//
//	pending -> terminal
func (r *stepRecorder) FinishStep(ctx context.Context, step Event) error {
	if step.Context.Target == nil {
		return externalFailure(
			ctx,
			"record external step result",
			r.parent.EventID,
			errStepRequiresATarget,
		)
	}

	key := targetKey(*step.Context.Target)
	r.mutex.Lock()
	startedAt, begun := r.started[key]
	r.mutex.Unlock()
	if !begun {
		return externalFailure(
			ctx,
			"record external step result",
			r.parent.EventID,
			validationError(
				fmt.Sprintf(
					"step %s did not begin in this attempt",
					targetLabel(*step.Context.Target),
				),
			),
		)
	}

	if r.parent.Context.Phase == PhaseAttempt {
		r.mutex.Lock()
		defer r.mutex.Unlock()
		r.finished[key] = step.Outcome

		return nil
	}

	event := r.stepEvent(step, startedAt, clock.Now().UTC())
	event.EventID = uuid.Must(uuid.NewV7())
	event.Context.Phase = PhaseResult
	if err := ValidateEvent(event); err != nil {
		return externalFailure(ctx, "record external step result", event.EventID, err)
	}

	if err := r.outbox.WriteOutbox(ctx, event); err != nil {
		return externalFailure(ctx, "record external step result", event.EventID, err)
	}

	r.mutex.Lock()
	defer r.mutex.Unlock()
	r.finished[key] = event.Outcome

	return nil
}
