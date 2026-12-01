package main

import (
	"flag"
	"testing"
)

// TestAIDefaultsToClaudeCode: with no -ai the readings go through the claude
// CLI; the API is only an explicit choice.
func TestAIDefaultsToClaudeCode(t *testing.T) {
	fs := flag.NewFlagSet("gpt-vnx", flag.ContinueOnError)
	aiFlag(fs)
	if f := fs.Lookup("ai"); f == nil || f.DefValue != "claude-code" {
		t.Fatalf("-ai default %v, want claude-code", f)
	}
}
