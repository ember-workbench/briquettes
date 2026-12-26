package workitems

import (
	"context"

	"github.com/looplab/fsm"

	"github.com/ember-workbench/briquettes/internal/apperr"
)

type lifecycleEvent string

const (
	startupAccepted lifecycleEvent = "startup_accepted"
	startupFailed   lifecycleEvent = "startup_failed"
	complete        lifecycleEvent = "complete"
	cancelItem      lifecycleEvent = "cancel"
)

var lifecycle = fsm.Events{
	{Name: string(startupAccepted), Src: []string{string(StatusPending)}, Dst: string(StatusOpen)},
	{Name: string(startupFailed), Src: []string{string(StatusPending)}, Dst: string(StatusFailed)},
	{Name: string(complete), Src: []string{string(StatusOpen)}, Dst: string(StatusCompleted)},
	{Name: string(cancelItem), Src: []string{string(StatusPending), string(StatusFailed), string(StatusOpen)}, Dst: string(StatusCanceled)},
}

func (item WorkItem) startupPending() bool {
	return item.Status == StatusPending && item.StatusReason != nil && *item.StatusReason == ReasonForemanStartupPending
}

func (item *WorkItem) transition(ctx context.Context, event lifecycleEvent) error {
	machine := fsm.NewFSM(string(item.Status), lifecycle, nil)
	if !machine.Can(string(event)) {
		return apperr.ErrConflict
	}
	if err := machine.Event(ctx, string(event)); err != nil {
		return err
	}
	item.Status = Status(machine.Current())
	item.StatusReason = nil
	if item.Status == StatusFailed {
		reason := ReasonForemanStartupFailed
		item.StatusReason = &reason
	}
	return nil
}
