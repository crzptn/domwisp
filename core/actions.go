package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/andybalholm/cascadia"
	"golang.org/x/net/html"
)

// Errors returned by selector actions and [Session.WaitFor].
var (
	ErrSelector    = errors.New("invalid CSS selector")
	ErrAmbiguous   = errors.New("selector matches multiple elements")
	ErrWaitTimeout = errors.New("timed out waiting for element")
)

// Action is one browser operation. Target an element by Ref or Selector.
// For query, Ref scopes the selector to descendants of that element.
type Action struct {
	Op             string       `json:"op"`
	URL            string       `json:"url,omitempty"`
	Path           string       `json:"path,omitempty"`
	Filename       string       `json:"filename,omitempty"`
	Files          []UploadFile `json:"files,omitzero"`
	Ref            int          `json:"ref,omitempty"`
	Selector       string       `json:"selector,omitempty"`
	Selectors      bool         `json:"selectors,omitempty"` // Include generated selectors in this response.
	Offset         int          `json:"offset,omitempty"`    // Unicode code points for snapshot and html, elements for query.
	Limit          int          `json:"limit,omitempty"`
	ControlsLimit  int          `json:"controlsLimit,omitempty"`
	LandmarksLimit int          `json:"landmarksLimit,omitempty"`
	SelectorsSet   bool         `json:"-"` // Set to override a true session default with false.
	LimitSet       bool         `json:"-"` // Set to override the session limit with zero.
	Value          string       `json:"value,omitempty"`
	Key            string       `json:"key,omitempty"`
	Direction      string       `json:"direction,omitempty"`
	Amount         int          `json:"amount,omitempty"`
	Steps          int          `json:"steps,omitempty"` // Scroll repetitions. Zero defaults to one.
	MS             int          `json:"ms,omitempty"`
	Timeout        int          `json:"timeout,omitempty"`    // Milliseconds for waitFor.
	Background     bool         `json:"background,omitempty"` // Return without waiting for pending fetch and XHR requests.
}

type actionFields Action

type actionJSON struct {
	*actionFields
	Selectors *bool `json:"selectors,omitempty"`
	Limit     *int  `json:"limit,omitempty"`
}

// UnmarshalJSON distinguishes omitted preferences from explicit false and zero.
func (a *Action) UnmarshalJSON(data []byte) error {
	v := actionJSON{actionFields: new(actionFields)}
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	*a = Action(*v.actionFields)
	if v.Selectors != nil {
		a.Selectors, a.SelectorsSet = *v.Selectors, true
	}
	if v.Limit != nil {
		a.Limit, a.LimitSet = *v.Limit, true
	}
	return nil
}

func (a Action) MarshalJSON() ([]byte, error) {
	v := actionJSON{actionFields: (*actionFields)(&a)}
	if a.Selectors || a.SelectorsSet {
		v.Selectors = &a.Selectors
	}
	if a.Limit != 0 || a.LimitSet {
		v.Limit = &a.Limit
	}
	return json.Marshal(v)
}

// ClickSelector clicks the matching element. It returns [ErrAmbiguous]
// if the selector matches more than one element.
func (s *Session) ClickSelector(ctx context.Context, selector string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "click", Selector: selector})
}

// FillSelector fills a single editable control matching the CSS selector.
func (s *Session) FillSelector(ctx context.Context, selector, value string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "fill", Selector: selector, Value: value})
}

// Select chooses an enabled option by its value.
func (s *Session) Select(ctx context.Context, ref int, value string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "select", Ref: ref, Value: value})
}

// SelectOption chooses a value in the dropdown matching selector.
func (s *Session) SelectOption(ctx context.Context, selector, value string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "select", Selector: selector, Value: value})
}

// Press sends a key or shortcut such as "Shift+Tab" to the focused element.
func (s *Session) Press(ctx context.Context, key string) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "press", Key: key})
}

// Scroll moves the virtual viewport. A zero amount moves one viewport.
// Vertical scrolling stops at the bottom until the page adds content.
// Use [Session.Do] with [Action.Steps] to wait for pending fetch and XHR
// callbacks between repeated scrolls.
func (s *Session) Scroll(ctx context.Context, direction string, amount int) (Snapshot, error) {
	return s.Do(ctx, Action{Op: "scroll", Direction: direction, Amount: amount})
}

// WaitFor runs page events until an element matches selector or
// returns [ErrWaitTimeout]. The timeout cannot exceed one minute.
// A zero timeout checks the current document without running timers.
func (s *Session) WaitFor(ctx context.Context, selector string, timeout time.Duration) (Snapshot, error) {
	if timeout < 0 || timeout > time.Minute {
		return Snapshot{}, errors.New("wait outside supported range")
	}
	return s.Do(ctx, Action{Op: "waitFor", Selector: selector, Timeout: int(timeout.Milliseconds())})
}

func validKey(key string) bool {
	if key == "" || len(key) > 80 {
		return false
	}
	for key != "+" {
		mod, rest, ok := strings.Cut(key, "+")
		if !ok {
			break
		}
		switch mod {
		case "Alt", "Control", "Ctrl", "Meta", "Shift":
			key = rest
		default:
			return false
		}
	}
	return key != ""
}

func compileSelector(selector string) (cascadia.Selector, error) {
	if len(selector) > 2048 || strings.TrimSpace(selector) == "" {
		return nil, ErrSelector
	}
	m, err := cascadia.Compile(selector)
	if err != nil {
		return nil, ErrSelector
	}
	return m, nil
}

func (p *page) target(a Action) (*html.Node, error) {
	if (a.Op == "press" || a.Op == "scroll") && a.Ref == 0 && a.Selector == "" {
		return nil, nil
	}
	n := p.refs[a.Ref]
	if a.Selector != "" {
		if a.Ref != 0 {
			return nil, errors.New("use either ref or selector")
		}
		match, err := compileSelector(a.Selector)
		if err != nil {
			return nil, err
		}
		for node := range p.doc.Descendants() {
			if node.Type == html.ElementNode && match(node) {
				if n != nil {
					return nil, ErrAmbiguous
				}
				n = node
			}
		}
	}
	inspect := a.Op == "snapshot" || a.Op == "html" || a.Op == "query"
	if n == nil || (!inspect && disabled(n)) {
		return nil, ErrTarget
	}
	for node := n; node != nil; node = node.Parent {
		if node == p.doc {
			return n, nil
		}
		if hidden(node) || (inspect && node != n && privateContents(node)) {
			break
		}
	}
	return nil, ErrTarget
}

func (t *turn) scroll(a Action) error {
	if a.Amount < 0 {
		return errors.New("scroll amount must be nonnegative")
	}
	switch a.Direction {
	case "", "down", "up", "left", "right", "top", "bottom":
	default:
		return errors.New("invalid scroll direction")
	}
	if a.Steps < 0 || a.Steps > maxRequests {
		return fmt.Errorf("scroll steps must be 0 to %d", maxRequests)
	}
	p := t.page
	for i := range max(1, a.Steps) {
		if i > 0 {
			if err := t.settle(); err != nil {
				return err
			}
			if t.page != p {
				return nil
			}
		}
		if err := t.ctx.Err(); err != nil {
			return err
		}
		n, err := p.target(a)
		if err != nil {
			return err
		}
		moved, err := p.scrollStep(t, p.id(n), a)
		if err != nil {
			return err
		}
		if p.next != nil {
			return t.navigate(p.next)
		}
		if !moved {
			break
		}
	}
	return nil
}

func (t *turn) wait(a Action) error {
	if t.page == nil {
		return errors.New("open a page first")
	}
	ms := a.MS
	var match cascadia.Selector
	if a.Op == "waitFor" {
		if a.Ref != 0 {
			return errors.New("waitFor requires a selector only")
		}
		var err error
		match, err = compileSelector(a.Selector)
		if err != nil {
			return err
		}
		ms = a.Timeout
	}
	if ms < 0 || ms > 60000 {
		return errors.New("wait must be 0 to 60000 ms")
	}
	return t.waitEvents(time.Duration(ms)*time.Millisecond, match, a.Background)
}
