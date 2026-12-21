package grader

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestRetry(t *testing.T) {
	t.Run("stops at the first success", func(t *testing.T) {
		calls := 0
		err := retry(t.Context(), time.Millisecond, 4*time.Millisecond, func() error {
			calls++
			if calls < 4 {
				return errors.New("grader down")
			}
			return nil
		})
		require.NoError(t, err)
		require.Equal(t, 4, calls)
	})

	t.Run("gives up when the context ends, with the last error", func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		down := errors.New("grader down")
		calls := 0
		err := retry(ctx, time.Hour, time.Hour, func() error {
			calls++
			cancel()
			return down
		})
		require.ErrorIs(t, err, down)
		require.Equal(t, 1, calls)
	})
}
