package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/crzptn/domwisp"
)

type recorder struct {
	actions []domwisp.Action
}

func (r *recorder) Do(_ context.Context, a domwisp.Action) (domwisp.Snapshot, error) {
	r.actions = append(r.actions, a)
	return domwisp.Snapshot{URL: a.URL}, nil
}

func TestWorkerRecoversAfterMalformedInput(t *testing.T) {
	var session recorder
	var out bytes.Buffer
	input := strings.NewReader(`{"op":"fill","value":"private"
{"op":"open","url":"/next"}
`)
	if err := Serve(t.Context(), &session, input, &out); err != nil {
		t.Fatal(err)
	}
	if len(session.actions) != 1 || session.actions[0].Op != "open" {
		t.Fatalf("unexpected actions: %+v", session.actions)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 || strings.Contains(out.String(), "private") {
		t.Fatalf("unexpected output: %s", out.String())
	}
	var failure struct{ Error string }
	var page domwisp.Snapshot
	if json.Unmarshal([]byte(lines[0]), &failure) != nil || failure.Error == "" ||
		json.Unmarshal([]byte(lines[1]), &page) != nil || page.URL != "/next" {
		t.Fatalf("expected error then snapshot, got %s", out.String())
	}
}
