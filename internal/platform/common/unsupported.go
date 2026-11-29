package common

import (
	"context"
	"fmt"

	"github.com/openovax/syskit/internal/domain"
)

type UnsupportedFiles struct{}

func (UnsupportedFiles) FindFileOwners(ctx context.Context, _ string) ([]domain.FileOwner, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%w: file owner scan", domain.ErrUnsupported)
}

func (UnsupportedFiles) FindProcessFiles(ctx context.Context, _ int32) ([]domain.FileOwner, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%w: process file scan", domain.ErrUnsupported)
}

type UnsupportedHandles struct{}

func (UnsupportedHandles) ListProcessHandles(ctx context.Context, _ int32) ([]domain.Handle, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("%w: process handle scan", domain.ErrUnsupported)
}
