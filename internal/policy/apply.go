package policy

// Apply returns a copy of p with the mutating request applied, using the
// same validation as the client. p itself is never modified.
func Apply(p Policy, r Request, o Opts) (Policy, error) {
	if !IsMutating(r.Cmd) {
		if r.Cmd == "sample_clear" {
			return p, Errf(CodeInvalidArgument, "sample_clear does not change policy")
		}
		return p, Errf(CodeUnknownCommand, "unsupported command %q", r.Cmd)
	}
	a := r.Args
	switch a.Scope {
	case "", ScopePort:
		if a.Port < 1 || a.Port > 65535 {
			return p, Errf(CodeInvalidArgument, "port %d out of range 1-65535", a.Port)
		}
	case ScopeHost:
		// Host-level lists carry no port. Only the list commands are scoped.
		if r.Cmd != "list_add" && r.Cmd != "list_rm" {
			return p, Errf(CodeInvalidArgument, "%s does not accept scope %q", r.Cmd, a.Scope)
		}
	default:
		return p, Errf(CodeInvalidArgument, "invalid scope %q", a.Scope)
	}
	q := p.Clone()
	var err error
	switch r.Cmd {
	case "set_mode":
		err = setMode(&q, a, o)
	case "set_mac_only":
		err = setMacOnly(&q, a)
	case "list_add":
		err = listAdd(&q, a, o)
	case "list_rm":
		err = listRm(&q, a)
	default:
		err = setSampling(&q, r.Cmd, a)
	}
	if err != nil {
		return p, err
	}
	if err := Validate(q, o.Ctx); err != nil {
		return p, err
	}
	return q, nil
}

// ensurePort returns the entry for port n, creating it with an explicit
// mode equal to the current effective mode.
func ensurePort(p *Policy, n int) *Port {
	if pp := p.Port(n); pp != nil {
		if pp.Mode == "" {
			pp.Mode = p.DefaultMode
		}
		return pp
	}
	p.Ports = append(p.Ports, Port{Port: n, Mode: p.DefaultMode})
	return &p.Ports[len(p.Ports)-1]
}

func setMode(p *Policy, a Args, o Opts) error {
	if !a.Mode.Valid() {
		return Errf(CodeInvalidArgument, "invalid mode %q", a.Mode)
	}
	if a.Mode == Deny && o.Ctx.IsProtected(a.Port) {
		return Errf(CodeProtectedPort, "port %d is protected, it can only be allow or monitor", a.Port)
	}
	cur := p.EffectiveMode(a.Port)
	pp := ensurePort(p, a.Port)
	n := len(pp.Whitelist) + len(pp.Blacklist)
	force := a.Force || o.SkipForce
	if a.Mode != cur && n > 0 && !force {
		return Errf(CodeNeedForce, "port %d: switching from %s to %s clears %d rule(s), use force to confirm", a.Port, cur, a.Mode, n)
	}
	if a.Mode == Deny && cur != Deny && !force {
		return Errf(CodeNeedForce, "port %d whitelist is empty, deny will drop all new connections, use force to confirm", a.Port)
	}
	pp.Mode = a.Mode
	if a.Mode != Deny {
		pp.Whitelist, pp.MacOnly = nil, false
	}
	if a.Mode != Monitor {
		pp.Blacklist, pp.Sampling = nil, nil
	}
	return nil
}

func setMacOnly(p *Policy, a Args) error {
	if m := p.EffectiveMode(a.Port); m != Deny {
		return Errf(CodeInvalidArgument, "port %d: mac_only is only valid for deny ports, mode is %s", a.Port, m)
	}
	ensurePort(p, a.Port).MacOnly = a.On
	return nil
}

func setSampling(p *Policy, cmd string, a Args) error {
	if m := p.EffectiveMode(a.Port); m != Monitor {
		return Errf(CodeInvalidArgument, "port %d: sampling is only valid for monitor ports, mode is %s", a.Port, m)
	}
	pp := ensurePort(p, a.Port)
	if pp.Sampling == nil {
		pp.Sampling = &Sampling{}
	}
	switch cmd {
	case "sample_enable", "sample_disable":
		on := cmd == "sample_enable"
		pp.Sampling.Enabled = &on
	case "sample_rate":
		if a.Rate == nil || *a.Rate < 0 {
			return Errf(CodeInvalidArgument, "port %d: rate must be >= 0", a.Port)
		}
		r := *a.Rate
		pp.Sampling.Rate = &r
	}
	return nil
}
