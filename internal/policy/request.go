package policy

import (
	"encoding/json"
	"time"
)

// Selector picks a rule for list_rm: by 1-based index or by value.
type Selector struct {
	Index int     `json:"index,omitempty"`
	Value *Target `json:"value,omitempty"`
}

// Args is the union of fields of every pgctl Request variant.
type Args struct {
	Port            int       `json:"port,omitempty"`
	Mode            Mode      `json:"mode,omitempty"`
	Force           bool      `json:"force,omitempty"`
	KeepEstablished bool      `json:"keep_established,omitempty"`
	On              bool      `json:"on,omitempty"`
	Kind            string    `json:"kind,omitempty"`
	Target          *Target   `json:"target,omitempty"`
	Comment         string    `json:"comment,omitempty"`
	TTLSecs         *int64    `json:"ttl_secs,omitempty"`
	Sel             *Selector `json:"sel,omitempty"`
	Rate            *int      `json:"rate,omitempty"`
	Limit           int       `json:"limit,omitempty"`
	Offset          int       `json:"offset,omitempty"`
	Sort            string    `json:"sort,omitempty"`
	Scope           string    `json:"scope,omitempty"`
}

// Scopes of the list commands: a single port or the host-wide public lists.
const (
	ScopePort = "port"
	ScopeHost = "host"
)

// Host reports whether the args address the host-level public lists.
func (a Args) Host() bool { return a.Scope == ScopeHost }

// scoped writes the port/scope pair that identifies the list a command targets.
// Host-level commands carry scope only; port-level ones stay on the wire format
// they had before scope existed.
func scoped(m map[string]any, a Args) {
	if a.Host() {
		m["scope"] = ScopeHost
		return
	}
	m["port"] = a.Port
}

// Request is a command with its arguments.
type Request struct {
	Cmd  string
	Args Args
}

// ParseRequest decodes the flat form used in op.request.
func ParseRequest(b []byte) (Request, error) {
	var r Request
	var head struct {
		Cmd string `json:"cmd"`
	}
	if err := json.Unmarshal(b, &head); err != nil {
		return r, Errf(CodeInvalidArgument, "invalid request: %v", err)
	}
	if err := json.Unmarshal(b, &r.Args); err != nil {
		return r, Errf(CodeInvalidArgument, "invalid request: %v", err)
	}
	r.Cmd = head.Cmd
	return r, nil
}

// ParseCmd decodes the nested form used in cmd.data ({"cmd":..,"args":{..}}).
func ParseCmd(b []byte) (Request, error) {
	var w struct {
		Cmd  string `json:"cmd"`
		Args Args   `json:"args"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return Request{}, Errf(CodeInvalidArgument, "invalid cmd: %v", err)
	}
	return Request{Cmd: w.Cmd, Args: w.Args}, nil
}

var mutating = map[string]bool{
	"set_mode": true, "set_mac_only": true, "list_add": true, "list_rm": true,
	"sample_enable": true, "sample_disable": true, "sample_rate": true,
}

// IsMutating reports whether cmd changes policy and needs a revision.
// sample_clear changes runtime data only and is not included.
func IsMutating(cmd string) bool { return mutating[cmd] }

// ArgsMap renders the args with exactly the fields each command defines
// (protocol.md 8.2/8.3), always including required booleans.
func (r Request) ArgsMap() map[string]any {
	a := r.Args
	m := map[string]any{}
	opt := func(k string, v any, present bool) {
		if present {
			m[k] = v
		}
	}
	switch r.Cmd {
	case "set_mode":
		m["port"], m["mode"], m["force"], m["keep_established"] = a.Port, a.Mode, a.Force, a.KeepEstablished
	case "set_mac_only":
		m["port"], m["on"] = a.Port, a.On
	case "list_add":
		m["kind"], m["target"], m["keep_established"], m["force"] = a.Kind, a.Target, a.KeepEstablished, a.Force
		scoped(m, a)
		opt("comment", a.Comment, a.Comment != "")
		opt("ttl_secs", a.TTLSecs, a.TTLSecs != nil)
	case "list_rm":
		m["kind"], m["sel"], m["keep_established"] = a.Kind, a.Sel, a.KeepEstablished
		scoped(m, a)
	case "sample_enable", "sample_disable", "config_get":
		m["port"] = a.Port
	case "sample_rate":
		m["port"], m["rate"] = a.Port, a.Rate
	case "list_ls":
		m["kind"] = a.Kind
		scoped(m, a)
	case "stats", "sample_clear", "samples":
		opt("port", a.Port, a.Port != 0)
		opt("limit", a.Limit, a.Limit != 0)
		opt("offset", a.Offset, a.Offset != 0)
		opt("sort", a.Sort, a.Sort != "")
	}
	return m
}

// Opts controls Apply.
type Opts struct {
	Ctx       Ctx
	Now       time.Time
	SkipForce bool       // op merge: the local side already confirmed
	ExpiresAt *time.Time // op.expires_at overrides ttl_secs
}
