package cmd

import (
	"strings"
	"testing"
)

func TestListConfiguration(t *testing.T) {
	if listCmd.Flags().Lookup("all") == nil {
		t.Error("listCmd missing 'all' flag")
	}
	if listCmd.Flags().Lookup("agent") == nil {
		t.Error("listCmd missing 'agent' flag")
	}

	if listRootCmd.Flags().Lookup("all") == nil {
		t.Error("listRootCmd missing 'all' flag")
	}
}

func TestListRootCommand(t *testing.T) {
	if listRootCmd.Use != "list" {
		t.Errorf("Expected use 'list', got '%s'", listRootCmd.Use)
	}
}

func TestAgentDetails(t *testing.T) {
	got := agentDetails([]string{"antigravity", "claude"}, false)
	if len(got) != 2 || got[0] != (AgentDetail{Key: "antigravity", DisplayName: "Antigravity", ViaStore: true}) ||
		got[1] != (AgentDetail{Key: "claude", DisplayName: "Claude Code"}) {
		t.Errorf("project agentDetails = %+v", got)
	}
	if names := tableAgents(got); len(names) != 1 || names[0] != "Claude Code" {
		t.Errorf("tableAgents = %v", names)
	}
	// Globally every agent has its own directory: none reads via the store.
	for _, d := range agentDetails([]string{"antigravity"}, true) {
		if d.ViaStore {
			t.Errorf("global agentDetails = %+v", d)
		}
	}
	if agentDetails(nil, false) != nil {
		t.Error("no agents should omit agents_detail")
	}
}

func TestE2E_ListRedactsLegacySources(t *testing.T) {
	e := newE2E(t)
	e.Write("ask.yaml", "version: '1.2'\nskills: [example]\nskills_info:\n  - name: example\n    url: https://user:private@github.com/example/repo.git?key=private\n")
	for _, args := range [][]string{{"list"}, {"list", "--json"}} {
		out := e.MustRun(0, args...).Stdout
		if strings.Contains(out, "private") || !strings.Contains(out, "example/repo") {
			t.Fatalf("unexpected list: %s", out)
		}
	}
}
