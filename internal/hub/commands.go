package hub

import (
	"encoding/json"
	"errors"
)

// ErrUnsupportedCommand means hello.commands does not list the command.
// A missing commands field uses baselineCommands instead.
var ErrUnsupportedCommand = errors.New("client does not accept command")

// baselineCommands is the set used when hello omits commands (protocol.md 3.1).
var baselineCommands = map[string]bool{
	"list": true, "stats": true, "samples": true, "config_get": true, "list_ls": true,
	"procs": true, "egress": true, "set_mode": true, "set_mac_only": true,
	"list_add": true, "list_rm": true, "sample_enable": true, "sample_disable": true,
	"sample_rate": true, "sample_clear": true, "upgrade": true,
}

// Supports reports whether cmd may be sent to this hello.
func (h Hello) Supports(cmd string) bool {
	if h.Commands == nil {
		return baselineCommands[cmd]
	}
	return containsCmd(*h.Commands, cmd)
}

// SupportsCommand reports whether a stored commands column accepts cmd.
// A nil or JSON null value is the baseline set.
func SupportsCommand(commands json.RawMessage, cmd string) bool {
	if len(commands) == 0 || string(commands) == "null" {
		return baselineCommands[cmd]
	}
	var names []string
	if json.Unmarshal(commands, &names) != nil {
		return false
	}
	return containsCmd(names, cmd)
}

func containsCmd(names []string, cmd string) bool {
	for _, name := range names {
		if name == cmd {
			return true
		}
	}
	return false
}

// encodeCommands stores a hello.commands value. Nil stays SQL NULL.
func encodeCommands(names *[]string) json.RawMessage {
	if names == nil {
		return nil
	}
	b, err := json.Marshal(names)
	if err != nil {
		return nil
	}
	return b
}

// liveCommands prefers the connection's latest hello over the stored column.
func liveCommands(c *Conn, stored json.RawMessage) json.RawMessage {
	if c != nil {
		return encodeCommands(c.hello.Commands)
	}
	return stored
}
