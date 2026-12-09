package script

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/dop251/goja"
)

// timedOut is returned when the script's time ran out while Go was waiting
// for a timer (no JS was running, so the VM interrupt was not seen yet).
type timedOut struct{ msg string }

func (e *timedOut) Error() string { return e.msg }

// isTimeout reports whether err means the script ran out of time.
func isTimeout(err error) bool {
	var intr *goja.InterruptedError
	var to *timedOut
	return errors.As(err, &intr) || errors.As(err, &to)
}

type timer struct {
	id       int64
	seq      int64 // creation order breaks ties between equal deadlines
	at       time.Time
	interval time.Duration // > 0 for setInterval
	fn       goja.Callable
	args     []goja.Value
}

// loop is the script's event loop: setTimeout/setInterval/setImmediate
// timers fired from Go. Promise jobs (microtasks) run by themselves after
// every call into the VM; timers are what a promise may still wait for.
type loop struct {
	timers  []*timer
	nextID  int64
	done    <-chan struct{} // closed when the script times out
	timeout string
}

func (l *loop) add(fn goja.Callable, delay time.Duration, interval bool, args []goja.Value) int64 {
	if delay < 0 {
		delay = 0
	}
	l.nextID++
	t := &timer{id: l.nextID, seq: l.nextID, at: time.Now().Add(delay), fn: fn, args: args}
	if interval {
		t.interval = max(delay, time.Millisecond)
	}
	l.timers = append(l.timers, t)
	return t.id
}

func (l *loop) clear(id int64) {
	for i, t := range l.timers {
		if t.id == id {
			l.timers = append(l.timers[:i], l.timers[i+1:]...)
			return
		}
	}
}

// next removes and returns the timer that fires first.
func (l *loop) next() *timer {
	if len(l.timers) == 0 {
		return nil
	}
	sort.SliceStable(l.timers, func(i, j int) bool {
		if l.timers[i].at.Equal(l.timers[j].at) {
			return l.timers[i].seq < l.timers[j].seq
		}
		return l.timers[i].at.Before(l.timers[j].at)
	})
	t := l.timers[0]
	l.timers = l.timers[1:]
	return t
}

// run fires timers in order until settled() is true or none are left.
// A callback that throws ends the loop with its error, like an uncaught
// exception would end a Node process.
func (l *loop) run(settled func() bool) error {
	for settled == nil || !settled() {
		t := l.next()
		if t == nil {
			return nil
		}
		if d := time.Until(t.at); d > 0 {
			wait := time.NewTimer(d)
			select {
			case <-l.done:
				wait.Stop()
				return &timedOut{msg: l.timeout}
			case <-wait.C:
			}
		}
		if t.interval > 0 {
			t.at = time.Now().Add(t.interval)
			l.nextID++
			t.seq = l.nextID
			l.timers = append(l.timers, t)
		}
		if _, err := t.fn(goja.Undefined(), t.args...); err != nil {
			return err
		}
	}
	return nil
}

// await waits for v when it is a promise (an async before/after, a test
// returning a promise) and returns its value. A rejection becomes an error.
func (b *bridge) await(v goja.Value) (goja.Value, error) {
	if v == nil {
		return goja.Undefined(), nil
	}
	p, ok := v.Export().(*goja.Promise)
	if !ok {
		return v, nil
	}
	pending := func() bool { return p.State() == goja.PromiseStatePending }
	if err := b.loop.run(func() bool { return !pending() }); err != nil {
		return nil, err
	}
	switch p.State() {
	case goja.PromiseStateFulfilled:
		return p.Result(), nil
	case goja.PromiseStateRejected:
		return nil, errors.New(valueMessage(p.Result()))
	default:
		return nil, errors.New("returned a promise that never settles (nothing left to wait for)")
	}
}

// timerFuncs are the native halves of setTimeout & co.
func (b *bridge) timerFuncs() map[string]any {
	add := func(interval bool) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			fn, ok := goja.AssertFunction(call.Argument(0))
			if !ok {
				panic(b.vm.NewTypeError("callback must be a function"))
			}
			ms := call.Argument(1).ToFloat()
			if ms != ms { // NaN
				ms = 0
			}
			var args []goja.Value
			if len(call.Arguments) > 2 {
				args = append(args, call.Arguments[2:]...)
			}
			return b.vm.ToValue(b.loop.add(fn, time.Duration(ms*float64(time.Millisecond)), interval, args))
		}
	}
	return map[string]any{
		"setTimeout":  add(false),
		"setInterval": add(true),
		"clearTimer": func(id goja.Value) {
			if id == nil || goja.IsUndefined(id) || goja.IsNull(id) {
				return
			}
			b.loop.clear(id.ToInteger())
		},
	}
}

// valueMessage renders a thrown/rejected JS value: "Name: message" for
// errors, the value as text otherwise.
func valueMessage(v goja.Value) string {
	if v == nil {
		return "undefined"
	}
	if obj, ok := v.(*goja.Object); ok {
		if m := obj.Get("message"); m != nil && !goja.IsUndefined(m) {
			if n := obj.Get("name"); n != nil && !goja.IsUndefined(n) {
				return n.String() + ": " + m.String()
			}
			return m.String()
		}
	}
	return fmt.Sprint(v.String())
}
