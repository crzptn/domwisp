package core

import (
	"time"

	"github.com/grafana/sobek"
)

type pageClock struct {
	started time.Time
	real    bool
	virtual time.Duration
	nextID  int
	timers  map[int]pageTimer
}

type pageTimer struct {
	id           int
	at, interval time.Duration
	callback     sobek.Callable
}

func (c *pageClock) now() time.Duration {
	if c.real {
		return time.Since(c.started)
	}
	return c.virtual
}

func (p *page) setTimer(fn sobek.Value, ms int64, repeat bool) int {
	run, ok := sobek.AssertFunction(fn)
	if !ok || len(p.clock.timers) >= 4096 {
		panic(p.vm.NewTypeError("invalid callback or too many timers"))
	}
	c := &p.clock
	c.nextID++
	delay := time.Duration(max(0, min(ms, 1<<31-1))) * time.Millisecond
	timer := pageTimer{id: c.nextID, callback: run}
	if c.real || repeat {
		delay = max(time.Millisecond, delay)
	}
	if repeat {
		if c.real {
			delay = max(4*time.Millisecond, delay)
		}
		timer.interval = delay
	}
	timer.at = c.now() + delay
	c.timers[timer.id] = timer
	return timer.id
}

func (c *pageClock) next() pageTimer {
	var next pageTimer
	for _, timer := range c.timers {
		if next.id == 0 || timer.at < next.at || timer.at == next.at && timer.id < next.id {
			next = timer
		}
	}
	return next
}

func (c *pageClock) alarm(timer pageTimer) <-chan time.Time {
	if timer.id == 0 {
		return nil
	}
	return time.After(timer.at - c.now())
}

func (t *turn) fire(timer pageTimer) error {
	c := &t.page.clock
	if timer.interval == 0 {
		delete(c.timers, timer.id)
	} else {
		timer.at = c.now() + timer.interval
		c.timers[timer.id] = timer
	}
	return t.callback(func() error {
		_, err := timer.callback(sobek.Undefined())
		return err
	})
}
