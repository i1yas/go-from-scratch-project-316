package testutils

import (
	"context"
	"sync"
)

// TestDeadlineContext is custom context that allows trigger [context.DeadlineExceeded] manually
type TestDeadlineContext struct {
	context.Context
	parent     context.Context
	done       chan struct{}
	joinedDone chan struct{}
	once       sync.Once
}

// NewTestDeadlineContext takes parent context and creates [TestDeadlineContext]
func NewTestDeadlineContext(parentCtx context.Context) *TestDeadlineContext {
	done := make(chan struct{})
	joinedDone := make(chan struct{})

	go func() {
		select {
		case <-parentCtx.Done():
		case <-done:
			close(joinedDone)
		}
	}()

	return &TestDeadlineContext{
		Context:    parentCtx,
		parent:     parentCtx,
		done:       done,
		joinedDone: joinedDone,
	}
}

// Done implements Done method of [context.Context]
func (ctx *TestDeadlineContext) Done() <-chan struct{} {
	return ctx.joinedDone
}

// Err implements Err method of [context.Context]
func (ctx *TestDeadlineContext) Err() error {
	select {
	case <-ctx.done:
		return context.DeadlineExceeded
	default:
		return ctx.parent.Err()
	}
}

// Expire triggers [context.DeadlineExceeded] error
func (ctx *TestDeadlineContext) Expire() {
	ctx.once.Do(func() {
		close(ctx.done)
	})
}
