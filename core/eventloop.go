package core

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/andybalholm/cascadia"
)

// Only the session loop enters Sobek or touches the DOM. HTTP workers return
// plain data to the document that started the request.
type eventLoop struct {
	ctx      context.Context
	stop     context.CancelFunc
	done     chan struct{}
	commands chan command
	real     bool
	slots    chan struct{}
	workers  sync.WaitGroup
}

type command struct {
	ctx    context.Context
	action Action
	reply  chan outcome
}

type outcome struct {
	snapshot Snapshot
	err      error
}

func (s *Session) startLoop(cfg JavaScriptConfig) {
	loop := &s.loop
	loop.ctx, loop.stop = context.WithCancel(context.Background())
	loop.done = make(chan struct{})
	loop.commands = make(chan command)
	loop.real = cfg.Timers == "real"
	loop.slots = make(chan struct{}, cfg.MaxConcurrentRequests)
	go s.runLoop()
}

// Close cancels active work and waits for the session and its HTTP workers to stop.
func (s *Session) Close() {
	s.loop.stop()
	<-s.loop.done
}

func (s *Session) newTurn(ctx context.Context) *turn {
	budget := new(requestBudget)
	budget.scripts.remaining.Store(s.scripts.maxBytes)
	return &turn{ctx: ctx, session: s, page: s.page, requestBudget: budget}
}

func (s *Session) runLoop() {
	loop := &s.loop
	defer close(loop.done)
	for loop.ctx.Err() == nil {
		var results <-chan networkResult
		var wake <-chan time.Time
		var timer pageTimer
		if p := s.page; p != nil {
			results = p.results
			if loop.real {
				timer = p.clock.next()
				wake = p.clock.alarm(timer)
			}
		}
		select {
		case <-loop.ctx.Done():
		case cmd := <-loop.commands:
			snap, err := s.perform(cmd.ctx, cmd.action)
			cmd.reply <- outcome{snap, err}
		case result := <-results:
			s.background(func(t *turn) error { return t.complete(result) })
		case <-wake:
			s.background(func(t *turn) error { return t.fire(timer) })
		}
	}
	if s.page != nil {
		s.page.cancelRequests()
	}
	loop.workers.Wait()
	s.profile.save()
	s.release()
}

func (s *Session) background(run func(*turn) error) {
	ctx, cancel := context.WithTimeout(s.loop.ctx, 30*time.Second)
	defer cancel()
	if err := run(s.newTurn(ctx)); err != nil && s.page != nil {
		s.page.warn("background event failed")
	}
	if err := s.profile.save(); err != nil && s.page != nil {
		s.page.warn("saving session failed")
	}
}

func (t *turn) callback(run func() error) error {
	p := t.page
	err := p.withTurn(t, func() error {
		if err := run(); err != nil {
			p.warn(p.scriptError("JavaScript callback failed", err).Error())
		}
		return nil
	})
	if err == nil && p.next != nil {
		return t.navigate(p.next)
	}
	return err
}

// settle waits for requests spawned by callbacks too, without advancing virtual time.
func (t *turn) settle() error {
	for t.page.pendingCount() > 0 {
		if err := t.ctx.Err(); err != nil {
			return err
		}
		var timer pageTimer
		if t.page.clock.real {
			timer = t.page.clock.next()
		}
		if err := t.receive(timer, nil); err != nil {
			return err
		}
	}
	return nil
}

func (t *turn) receive(timer pageTimer, deadline <-chan time.Time) error {
	p := t.page
	select {
	case <-t.ctx.Done():
		return t.ctx.Err()
	case <-deadline:
		return ErrWaitTimeout
	case result := <-p.results:
		return t.complete(result)
	case <-p.clock.alarm(timer):
		return t.fire(timer)
	}
}

func (t *turn) waitEvents(duration time.Duration, match cascadia.Selector, background bool) error {
	remaining := duration
	end := time.Now().Add(duration)
	var deadline <-chan time.Time
	if t.page.clock.real || match != nil {
		deadline = time.After(duration)
	}
	for steps := 0; ; steps++ {
		if err := t.ctx.Err(); err != nil {
			return err
		}
		p := t.page
		if match != nil && cascadia.Query(p.doc, match) != nil {
			return nil
		}
		if match != nil && duration == 0 {
			return ErrWaitTimeout
		}
		if steps >= 1000 {
			return errors.New("timer limit reached")
		}
		timer := p.clock.next()
		if p.clock.real {
			if time.Now().Before(end) {
				err := t.receive(timer, deadline)
				if err == nil {
					continue
				}
				if err != ErrWaitTimeout {
					return err
				}
			}
		} else {
			select {
			case result := <-p.results:
				if err := t.complete(result); err != nil {
					return err
				}
				continue
			default:
			}
			if timer.id != 0 && timer.at <= p.clock.virtual+remaining {
				remaining -= timer.at - p.clock.virtual
				p.clock.virtual = timer.at
				if err := t.fire(timer); err != nil {
					return err
				}
				continue
			}
			live := len(p.sockets) > 0 || len(p.sources) > 0 || len(p.pending) > 0
			if (!background && p.pendingCount() > 0) || (match != nil && live) {
				if err := t.receive(pageTimer{}, deadline); err != nil {
					return err
				}
				continue
			}
			p.clock.virtual += remaining
		}
		if match != nil {
			return ErrWaitTimeout
		}
		return nil
	}
}
