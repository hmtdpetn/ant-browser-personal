package backend

import (
	"errors"
	"slices"
	"sync"
	"time"
)

type RuntimeLimits struct {
	MaxRunning int `json:"maxRunning"`
	IntervalMS int `json:"intervalMs"`
}
type QueueState struct {
	Limits   RuntimeLimits `json:"limits"`
	Occupied int           `json:"occupied"`
	Waiting  []string      `json:"waiting"`
}
type launchWait struct {
	id        string
	cancelled bool
}
type launchGate struct {
	mu       sync.Mutex
	limits   RuntimeLimits
	running  map[string]bool
	starting map[string]bool
	queue    []*launchWait
	changed  chan struct{}
	closed   bool
	pause    string
	last     time.Time
}

func (g *launchGate) signal() {
	if g.changed != nil {
		close(g.changed)
	}
	g.changed = make(chan struct{})
}
func (g *launchGate) configure(l RuntimeLimits) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.limits = l
	g.signal()
}
func (g *launchGate) occupied() int {
	n := len(g.running)
	for id := range g.starting {
		if !g.running[id] {
			n++
		}
	}
	return n
}
func (g *launchGate) setRunning(id string, yes bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.running == nil {
		g.running = map[string]bool{}
	}
	if yes {
		g.running[id] = true
	} else {
		delete(g.running, id)
	}
	g.signal()
}
func (g *launchGate) stopWaiting(id string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	for i, item := range g.queue {
		if item.id == id {
			item.cancelled = true
			g.queue = slices.Delete(g.queue, i, i+1)
			g.signal()
			return true
		}
	}
	return false
}
func (g *launchGate) close() {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.closed = true
	g.queue = nil
	g.signal()
}
func (g *launchGate) pauseWhenIdle(message string) (func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed || g.pause != "" || g.occupied() > 0 || len(g.queue) > 0 {
		return nil, errors.New("仍有运行、启动或排队的实例，请稍后重试")
	}
	g.pause = message
	return func() { g.mu.Lock(); defer g.mu.Unlock(); g.pause = ""; g.signal() }, nil
}

// Wait outside browserMgr.Mutex. Stopping a browser and cancelling a request
// must remain possible while every slot is occupied.
func (g *launchGate) enter(id string) (func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return nil, errors.New("程序正在退出")
	}
	if g.pause != "" {
		return nil, errors.New(g.pause)
	}
	if g.running[id] {
		return func() {}, nil
	}
	if g.starting[id] {
		return nil, errors.New("实例正在启动")
	}
	for _, w := range g.queue {
		if w.id == id {
			return nil, errors.New("实例已在启动队列中")
		}
	}
	if g.starting == nil {
		g.starting = map[string]bool{}
	}
	w := &launchWait{id: id}
	g.queue = append(g.queue, w)
	g.signal()
	for {
		if w.cancelled || g.closed {
			return nil, errors.New("启动请求已取消")
		}
		wait := time.Duration(0)
		if g.queue[0] == w && (g.limits.MaxRunning <= 0 || g.occupied() < g.limits.MaxRunning || g.running[id]) {
			wait = time.Until(g.last.Add(time.Duration(g.limits.IntervalMS) * time.Millisecond))
			if wait <= 0 || g.running[id] {
				g.queue = g.queue[1:]
				g.starting[id] = true
				g.last = time.Now()
				g.signal()
				return func() { g.mu.Lock(); defer g.mu.Unlock(); delete(g.starting, id); g.signal() }, nil
			}
		}
		changed := g.changed
		g.mu.Unlock()
		if wait > 0 {
			timer := time.NewTimer(wait)
			select {
			case <-timer.C:
			case <-changed:
				timer.Stop()
			}
		} else {
			<-changed
		}
		g.mu.Lock()
	}
}

func (a *App) RuntimeQueue() QueueState {
	g := &a.personal.gate
	g.mu.Lock()
	defer g.mu.Unlock()
	state := QueueState{Limits: g.limits, Occupied: g.occupied(), Waiting: []string{}}
	for _, w := range g.queue {
		state.Waiting = append(state.Waiting, w.id)
	}
	return state
}
func (a *App) RuntimeSaveLimits(settings RuntimeLimits) error {
	if settings.MaxRunning < 0 || settings.MaxRunning > 9999 || settings.IntervalMS < 0 || settings.IntervalMS > 60000 {
		return errors.New("实例上限为 0–9999，间隔为 0–60000 毫秒")
	}
	if err := a.writeOption("launch", settings); err != nil {
		return err
	}
	a.personal.gate.configure(settings)
	return nil
}
func (a *App) RuntimeCancelLaunch(id string) bool { return a.personal.gate.stopWaiting(id) }
