package modelrouter

import (
	"sync"
	"time"
)

// Cooler tracks per-ref model health/cooling state in memory.
type Cooler struct {
	mu    sync.Mutex
	state map[string]*ModelHealth
}

func NewCooler() *Cooler {
	return &Cooler{state: make(map[string]*ModelHealth)}
}

func (c *Cooler) Get(ref string) ModelHealth {
	c.mu.Lock()
	defer c.mu.Unlock()
	h, ok := c.state[ref]
	if !ok {
		return ModelHealth{Ref: ref, Status: StatusOK}
	}
	cp := *h
	if cp.Status == StatusCooling && !cp.CoolUntil.IsZero() && time.Now().After(cp.CoolUntil) {
		cp.Status = StatusOK
		cp.CoolUntil = time.Time{}
		cp.LastError = ""
		h.Status = StatusOK
		h.CoolUntil = time.Time{}
		h.LastError = ""
	}
	return cp
}

func (c *Cooler) IsRoutable(ref string) bool {
	h := c.Get(ref)
	return h.Status == StatusOK
}

func (c *Cooler) MarkChecking(ref string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.ensure(ref)
	h.Status = StatusChecking
	h.LastCheck = time.Now()
}

func (c *Cooler) MarkOK(ref string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.ensure(ref)
	h.Status = StatusOK
	h.CoolUntil = time.Time{}
	h.LastError = ""
	h.LastCheck = time.Now()
}

func (c *Cooler) MarkFailure(ref string, fc FailClass, errMsg string) {
	status, secs := CoolingFor(fc)
	c.mu.Lock()
	defer c.mu.Unlock()
	h := c.ensure(ref)
	h.Status = status
	h.LastError = errMsg
	h.LastCheck = time.Now()
	if status == StatusCooling && secs > 0 {
		h.CoolUntil = time.Now().Add(time.Duration(secs) * time.Second)
	} else {
		h.CoolUntil = time.Time{}
	}
}

func (c *Cooler) Snapshot() []ModelHealth {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]ModelHealth, 0, len(c.state))
	now := time.Now()
	for _, h := range c.state {
		cp := *h
		if cp.Status == StatusCooling && !cp.CoolUntil.IsZero() && now.After(cp.CoolUntil) {
			cp.Status = StatusOK
			cp.CoolUntil = time.Time{}
			cp.LastError = ""
			h.Status = StatusOK
			h.CoolUntil = time.Time{}
			h.LastError = ""
		}
		out = append(out, cp)
	}
	return out
}

func (c *Cooler) ensure(ref string) *ModelHealth {
	h, ok := c.state[ref]
	if !ok {
		h = &ModelHealth{Ref: ref, Status: StatusOK}
		c.state[ref] = h
	}
	return h
}
