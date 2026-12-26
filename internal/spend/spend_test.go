package spend

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"testing"
)

func TestCost(t *testing.T) {
	oneHour := usage{Write: 1000}
	oneHour.Creation.OneHour = 1000
	for _, c := range []struct {
		model string
		usage usage
		want  float64
	}{
		{"claude-haiku-5-5", usage{Read: 100_000}, 0.001},
		{"claude-haiku-5-5", usage{Read: 100_001}, 0.00500005},
		{"claude-sonnet-5-6", oneHour, 0.004},
	} {
		got, ok := cost(c.model, c.usage)
		if !ok || math.Abs(got-c.want) > 1e-9 {
			t.Errorf("cost(%s, %+v) = %v, %v; want %v", c.model, c.usage, got, ok, c.want)
		}
	}
}

func TestCollectAndReport(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "proj", "session", "subagents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	line := `{"timestamp":"2026-12-26T00:00:00Z","message":{"id":"a","model":"claude-unknown","usage":{"input_tokens":100001}}}` + "\n"
	for name, body := range map[string]string{
		"agent-1.jsonl":     "not json\n" + line + line,
		"agent-1.meta.json": `{"agentType":"builder"}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	agents, err := Collect(Options{Root: root, Project: "proj"})
	if err != nil {
		t.Fatal(err)
	}
	want := Agent{Name: "builder", Runs: 1, Requests: 1, Over: 1, Unpriced: 1}
	if len(agents) != 1 || agents[0] != want {
		t.Fatalf("got %+v, want %+v", agents, want)
	}
	var out bytes.Buffer
	if code := Report(&out, agents, DefaultMaxOver); code != 1 {
		t.Errorf("code %d, want 1:\n%s", code, out.String())
	}
	if code := Report(&out, nil, DefaultMaxOver); code != 2 {
		t.Errorf("no builder requests: code %d, want 2", code)
	}
}
