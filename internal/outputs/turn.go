package outputs

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// errNoTurn means a step gave up waiting for its turn because its context
// ended, as at shutdown.
var errNoTurn = errors.New("gave up waiting to work on Plex outputs")

// turn lets one holder at a time work on managed outputs. The kinds of job
// run side by side (docs/adr/0031), and three of them touch outputs: the output
// jobs themselves, the new-media job when an auto-apply rule adds a film,
// and a sync when it judges drift. Each reads an output's record, then
// writes to Plex or acts on what it read; an addition landing inside an
// update would be lost from the record, and a sync judging an output half
// way through a write would call it drifted. So each takes the turn first
// and reads the record only once it holds it. The zero value is ready.
type turn struct {
	once sync.Once
	held chan struct{}
}

// take waits for the turn and returns the function that gives it back.
func (t *turn) take(ctx context.Context) (done func(), err error) {
	t.once.Do(func() { t.held = make(chan struct{}, 1) })
	select {
	case t.held <- struct{}{}:
		return func() { <-t.held }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %w", errNoTurn, ctx.Err())
	}
}
