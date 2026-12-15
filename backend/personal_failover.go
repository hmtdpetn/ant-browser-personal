package backend

import (
	"context"
	"fmt"
	"slices"
	"time"

	"ant-chrome/backend/internal/gateway"
	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const proxyPoolDest = "/browser/proxy-pool"

func (a *App) emitProxyChoices() {
	if a.ctx != nil {
		runtime.EventsEmit(a.ctx, "personal:proxies")
	}
}
func (a *App) rememberManagedRoute(profile, id string) {
	a.personal.mu.Lock()
	defer a.personal.mu.Unlock()
	if a.personal.managed == nil {
		a.personal.managed = map[string]string{}
	}
	if id == "" {
		delete(a.personal.managed, profile)
	} else {
		a.personal.managed[profile] = id
	}
}
func (a *App) isManagedRoute(profile, id string) bool {
	a.personal.mu.Lock()
	defer a.personal.mu.Unlock()
	return id != "" && a.personal.managed[profile] == id
}

type failoverState struct {
	route    string
	failures int
	cooldown time.Time
}

func (s *failoverState) due(route string, now time.Time) bool {
	if route != s.route {
		*s = failoverState{route: route}
	}
	return !now.Before(s.cooldown)
}
func (s *failoverState) failedThreeTimes(ok bool) bool {
	if ok {
		s.failures = 0
		return false
	}
	s.failures++
	if s.failures < 3 {
		return false
	}
	s.failures = 0
	return true
}
func (a *App) runProxyFailover(ctx context.Context) {
	timer := time.NewTicker(5 * time.Minute)
	defer timer.Stop()
	counts := map[string]*failoverState{}
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-timer.C:
			choices, err := a.PersonalProxyChoices()
			if err != nil {
				continue
			}
			active := map[string]bool{}
			for _, p := range choices.Policies {
				if ctx.Err() != nil {
					return
				}
				if !p.Failover {
					continue
				}
				active[p.ProfileID] = true
				if counts[p.ProfileID] == nil {
					counts[p.ProfileID] = &failoverState{}
				}
				a.checkPolicyRoute(ctx, now, p, choices, counts[p.ProfileID])
			}
			for id := range counts {
				if !active[id] {
					delete(counts, id)
				}
			}
		}
	}
}
func findFailoverMembers(c ProxyChoices, policy ProxyPolicy, route string) []string {
	if !policy.Failover || !slices.Contains(c.Policies, policy) {
		return nil
	}
	for _, set := range c.Sets {
		if set.ID == policy.SetID && slices.Contains(set.Members, route) {
			var out []string
			for _, key := range set.Members {
				if key != route && !slices.Contains(c.Missing, key) {
					out = append(out, key)
				}
			}
			return out
		}
	}
	return nil
}
func (a *App) managedGateway(id string) (gateway.Status, bool) {
	for _, s := range a.existingProxyGatewayStatuses() {
		if s.ProfileID == id && s.BrowserPID > 0 && s.Mode != gateway.ModeDirect && a.isManagedRoute(id, s.CurrentRouteID) {
			return s, true
		}
	}
	return gateway.Status{}, false
}

func (a *App) checkPolicyRoute(ctx context.Context, now time.Time, p ProxyPolicy, choices ProxyChoices, counter *failoverState) {
	id := p.ProfileID
	status, ok := a.managedGateway(id)
	if !ok {
		*counter = failoverState{}
		return
	}
	route := status.CurrentRouteID
	if !counter.due(route, now) {
		return
	}
	candidates := findFailoverMembers(choices, p, route)
	if len(candidates) == 0 {
		return
	}
	if !counter.failedThreeTimes(a.BrowserProxyTestSpeed(route).Ok) {
		return
	}
	// Test candidates conservatively, never change the database binding and never
	// try a direct route if the whole group or the test service is unavailable.
	for _, key := range candidates {
		if ctx.Err() != nil {
			return
		}
		if !a.BrowserProxyTestSpeed(key).Ok {
			continue
		}
		if ctx.Err() != nil {
			return
		}
		if a.tryFailover(status, p, key) {
			*counter = failoverState{route: key, cooldown: time.Now().Add(10 * time.Minute)}
			return
		}
		break
	}
	if ctx.Err() == nil {
		a.notify("proxy", "warning", "未切换代理", "连续三次检测未通过，组内没有可确认的替代节点或策略已变化。原连接保持不变。", proxyPoolDest)
	}
}
func (a *App) tryFailover(old gateway.Status, p ProxyPolicy, key string) bool {
	a.proxyCatalogMu.Lock()
	defer a.proxyCatalogMu.Unlock()
	a.personal.routes.Lock()
	defer a.personal.routes.Unlock()
	c, err := a.PersonalProxyChoices()
	if err != nil || !slices.Contains(findFailoverMembers(c, p, old.CurrentRouteID), key) {
		return false
	}
	var target BrowserProxy
	for _, n := range a.getLatestProxies() {
		if n.ProxyId == key && validSetNode(n) {
			target = n
			break
		}
	}
	if target.ProxyId == "" {
		return false
	}
	m := a.browserMgr
	m.Mutex.Lock()
	defer m.Mutex.Unlock()
	profile := m.Profiles[p.ProfileID]
	if profile == nil || !profile.Running || profile.Pid != old.BrowserPID {
		return false
	}
	live, ok := a.managedGateway(p.ProfileID)
	if !ok || live.CurrentRouteID != old.CurrentRouteID || live.BrowserPID != old.BrowserPID {
		return false
	}
	if _, err = a.switchProfileGateway(p.ProfileID, key, target.ProxyConfig, false); err != nil {
		return false
	}
	a.rememberManagedRoute(p.ProfileID, key)
	a.notify("proxy", "warning", "已在虚拟组内切换", fmt.Sprintf("%s 连续三次检测失败，已切至 %s。固定绑定未修改。", profile.ProfileName, target.ProxyName), proxyPoolDest)
	a.emitProxyChoices()
	return true
}
