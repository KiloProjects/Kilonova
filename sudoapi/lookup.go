package sudoapi

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/KiloProjects/kilonova/util/opt"
)

// found turns a repository lookup into a service result: absence becomes ErrNotFound, while a
// failed lookup is logged and stays an error that is not ErrNotFound.
func found[T any](ctx context.Context, what string, v opt.Option[T], err error) (*T, error) {
	if err != nil {
		slog.WarnContext(ctx, "Lookup failed", slog.String("entity", what), slog.Any("err", err))
		return nil, fmt.Errorf("couldn't get %s: %w", what, err)
	}
	if p := v.AsPtr(); p != nil {
		return p, nil
	}
	return nil, fmt.Errorf("%s not found: %w", what, ErrNotFound)
}
