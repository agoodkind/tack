package audit

import (
	"time"
)

// intentEvent builds and validates the pending intent event for step at now.
// The step must have a target.
func (r *stepRecorder) intentEvent(step Event, now time.Time) (Event, error) {
	event := r.stepEvent(step, now, now)
	event.EventID = StepIntentEventID(r.parent.Context.OperationID, *step.Context.Target)
	event.Context.Phase = r.parent.Context.Phase
	event.Context.CompletedAt = time.Time{}
	event.Context.CommittedSteps = nil
	event.Outcome = r.parent.Outcome
	event.Error = nil

	return event, ValidateEvent(event)
}

// noteBegun records that the step for target began at startedAt in this
// attempt.
func (r *stepRecorder) noteBegun(target Target, startedAt time.Time) {
	key := targetKey(target)
	r.mutex.Lock()
	defer r.mutex.Unlock()
	if _, begun := r.started[key]; !begun {
		r.order = append(r.order, key)
		r.labels[key] = targetLabel(target)
		r.started[key] = startedAt
	}
}

func (r *stepRecorder) stepEvent(step Event, startedAt, completedAt time.Time) Event {
	target := *step.Context.Target
	event := r.parent
	event.Entity = Entity{
		Type:       target.Kind,
		NodeType:   target.NodeType,
		ID:         target.ID,
		Identifier: target.Reference,
		Name:       target.Name,
	}
	event.Context.Target = &target
	event.Context.OperationID = StepOperationID(r.parent.Context.OperationID, target)
	event.Context.ParentOperationID = r.parent.Context.OperationID
	event.Context.StartedAt = startedAt
	event.Context.CompletedAt = completedAt
	event.Context.CommittedSteps = step.Context.CommittedSteps
	event.Delta = step.Delta
	event.Extra = step.Extra
	event.Outcome = step.Outcome
	event.Error = step.Error
	event.IdempotencyKey = ""
	event.OccurredAt = completedAt

	return event
}

// stepSummary lists the step labels that committed and the step labels that
// began without a recorded result, in the order the steps began.
type stepSummary struct {
	committed  []string
	unfinished []string
}

func (r *stepRecorder) summary() stepSummary {
	r.mutex.Lock()
	defer r.mutex.Unlock()
	var summary stepSummary

	for _, key := range r.order {
		outcome, finished := r.finished[key]
		switch {
		case !finished:
			summary.unfinished = append(summary.unfinished, r.labels[key])
		case outcome == OutcomeCompleted || outcome == OutcomePartiallyCompleted:
			summary.committed = append(summary.committed, r.labels[key])
		}
	}

	return summary
}
