package policy

import (
	"fmt"
	"testing"
	"time"
)

func TestValidateMaxRulesFast(t *testing.T) {
	p := Empty()
	port := Port{Port: 80, Mode: Deny}
	for i := 0; i < MaxRules; i++ {
		port.Whitelist = append(port.Whitelist, Rule{Target: Target{IP: fmt.Sprintf("10.%d.%d.%d", i/65536, i/256%256, i%256)}})
	}
	p.Ports = []Port{port}
	start := time.Now()
	if err := Validate(p, Ctx{}); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("validate took %v", d)
	}
}
