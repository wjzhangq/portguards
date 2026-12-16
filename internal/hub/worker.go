package hub

import (
	"encoding/json"
	"log/slog"
	"time"
)

// worker processes client messages in order. Replies to server requests are
// routed by readLoop directly, so the worker may block waiting for them.
func (c *Conn) worker(ph *phase) {
	if !ph.waiting() {
		c.h.sync(c)
	}
	deadline := time.NewTimer(c.h.opts.ReplyTimeout)
	defer deadline.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-deadline.C:
			if ph.waiting() {
				slog.Warn("client did not finish op catch-up", "mac", c.hello.MAC)
				c.closeWith(CloseHelloTimeout, "op catch-up timeout")
				return
			}
		case env := <-c.work:
			c.queuedBytes.Add(-int64(len(env.Data)))
			c.dispatch(ph, env)
		}
	}
}

func (c *Conn) dispatch(ph *phase, env Envelope) {
	switch env.Type {
	case "op":
		needSync := c.h.handleOp(c, ph, env)
		if ph.waiting() {
			return
		}
		if needSync || ph.syncDue {
			ph.syncDue = false
			c.h.sync(c)
		}
	case "ports_report", "stats_report", "event":
		if env.Type == "ports_report" {
			c.notePortsReport(env.Data)
			c.notePortListen(env.Data)
		}
		if env.Type == "event" {
			c.h.handleUpgradeEvent(c, env)
		}
		if c.h.OnReport != nil {
			c.h.OnReport(c, env)
		}
	case "ssh_events":
		c.h.handleSSHEvents(c, env)
	case "access_events":
		c.h.handleAccessEvents(c, env)
	case "egress_events":
		c.h.handleEgressEvents(c, env)
	case "samples_events":
		c.h.handleSampleEvents(c, env)
	case "sessions_report":
		c.h.handleSessions(c, env)
	case "egress_summary":
		c.h.handleEgressSummary(c, env)
	case "sampling_health":
		c.h.handleSamplingHealth(c, env)
	case "metrics_report":
		c.h.handleMetricsReport(c, env)
	case "procs_report":
		var rep ProcsReport
		if err := json.Unmarshal(env.Data, &rep); err != nil || rep.Procs == nil || len(rep.Procs) > maxProcRows {
			slog.Debug("ignoring invalid procs_report", "mac", c.hello.MAC)
			return
		}
		c.stateMu.Lock()
		c.procs = env.Data
		c.stateMu.Unlock()
	default:
		// late replies and unknown types need no answer
	}
}
