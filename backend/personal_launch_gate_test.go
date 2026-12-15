package backend

import (
	"fmt"
	"testing"
	"time"
)

func TestGateAndInbox(t *testing.T) {
	a, _ := testProxyServer(t)
	if err := a.RuntimeSaveLimits(RuntimeLimits{MaxRunning: 1}); err != nil {
		t.Fatal(err)
	}
	g := &a.personal.gate
	g.setRunning("existing", true)
	if _, err := g.pauseWhenIdle("paused"); err == nil {
		t.Fatal("allowed maintenance on live instance")
	}
	type result struct {
		release func()
		err     error
	}
	pending := func(id string) chan result {
		done := make(chan result, 1)
		go func() { release, err := g.enter(id); done <- result{release, err} }()
		limit := time.Now().Add(time.Second)
		for time.Now().Before(limit) {
			for _, v := range a.RuntimeQueue().Waiting {
				if v == id {
					return done
				}
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("not queued", id)
		return nil
	}
	one := pending("b")
	two := pending("c")
	if !a.RuntimeCancelLaunch("c") {
		t.Fatal("queue cancel failed")
	}
	if r := <-two; r.err == nil {
		t.Fatal("cancelled request launched")
	}
	g.setRunning("existing", false)
	select {
	case r := <-one:
		if r.err != nil {
			t.Fatal(r.err)
		}
		r.release()
	case <-time.After(time.Second):
		t.Fatal("queue stalled")
	}
	release, err := g.pauseWhenIdle("paused")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = g.enter("c"); err == nil {
		t.Fatal("launch allowed during restore")
	}
	release()
	for i := 0; i < 202; i++ {
		a.notify("info", "info", "测试", fmt.Sprint(i), "/settings")
	}
	inbox, err := a.InboxList()
	if err != nil || len(inbox) != 200 || inbox[0].Detail != "201" {
		t.Fatal("bounded inbox", err)
	}
	if err = a.InboxMarkRead(0); err != nil {
		t.Fatal(err)
	}
	inbox, _ = a.InboxList()
	if !inbox[0].Seen {
		t.Fatal("unread")
	}
	if err = a.InboxClear(); err != nil {
		t.Fatal(err)
	}
	inbox, _ = a.InboxList()
	if len(inbox) > 0 {
		t.Fatal("not cleared")
	}
}
