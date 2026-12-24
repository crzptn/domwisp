// Package worker connects a browser session to JSON Lines streams.
package worker

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"

	"github.com/crzptn/domwisp"
)

// Executor is the part of a browser session used by Serve. A host may wrap
// the session to approve actions or enforce its own policy before calling Do.
type Executor interface {
	Do(context.Context, domwisp.Action) (domwisp.Snapshot, error)
}

// Serve reads one action per line and writes one response per action until EOF.
// The caller owns the session and streams. Close a blocked input to stop reading.
func Serve(ctx context.Context, session Executor, in io.Reader, out io.Writer) error {
	lines := bufio.NewScanner(in)
	lines.Buffer(nil, 1<<20)
	enc := json.NewEncoder(out)
	for ctx.Err() == nil && lines.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		var action domwisp.Action
		var snapshot domwisp.Snapshot
		var err error
		if json.Unmarshal(lines.Bytes(), &action) != nil {
			err = errors.New("invalid command JSON")
		} else {
			snapshot, err = session.Do(ctx, action)
		}
		if err != nil {
			err = enc.Encode(map[string]string{"error": err.Error()})
		} else {
			err = enc.Encode(snapshot)
		}
		if err != nil {
			return err
		}
	}
	if err := lines.Err(); err != nil {
		return err
	}
	return ctx.Err()
}
