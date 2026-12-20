package service

import (
	"context"
	"time"
)

type directoryOperationUpdate func(ctx context.Context, status, lastPath, detail string) error

type directoryOperationProgress struct {
	ctx    context.Context
	update directoryOperationUpdate
}

func (p directoryOperationProgress) persist(lastPath, detail string) error {
	return p.update(p.ctx, "running", lastPath, detail)
}

func (p directoryOperationProgress) finalize(operationErr *error, lastPath *string) {
	status, detail := "completed", ""
	if *operationErr != nil {
		status, detail = "failed", (*operationErr).Error()
	}
	// Final bookkeeping must survive cancellation; remote writes keep
	// using the operation context and never use this cleanup context.
	progressCtx, cancel := context.WithTimeout(context.WithoutCancel(p.ctx), 5*time.Second)
	defer cancel()
	if err := p.update(progressCtx, status, *lastPath, detail); err != nil {
		*operationErr = err
	}
}
