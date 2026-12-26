// Package spend estimates Claude Code cost per agent from local transcripts.
package spend

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	longPrompt     = 100_000
	DefaultMaxOver = 10.0
)

type price struct{ input, read, write5m, write1h, output float64 }

var prices = map[string]price{
	"claude-haiku-5-5":  {0.10, 0.01, 0.125, 0.20, 0.50},
	"claude-sonnet-5-5": {2, 0.10, 2.50, 4, 10},
	"claude-sonnet-5-6": {2, 0.10, 2.50, 4, 10},
	"claude-opus-5-5":   {4, 0.20, 5, 8, 20},
	"claude-opus-5-6":   {4, 0.20, 5, 8, 20},
	"claude-fable-5-2":  {8, 0.20, 10, 16, 40},
}

type usage struct {
	Input    int `json:"input_tokens"`
	Read     int `json:"cache_read_input_tokens"`
	Write    int `json:"cache_creation_input_tokens"`
	Output   int `json:"output_tokens"`
	Creation struct {
		OneHour int `json:"ephemeral_1h_input_tokens"`
	} `json:"cache_creation"`
}

func (u usage) prompt() int { return u.Input + u.Read + u.Write }

func cost(model string, u usage) (float64, bool) {
	p, ok := prices[model]
	if !ok {
		return 0, false
	}
	usd := float64(u.Input)*p.input + float64(u.Read)*p.read +
		float64(u.Write-u.Creation.OneHour)*p.write5m + float64(u.Creation.OneHour)*p.write1h +
		float64(u.Output)*p.output
	if model == "claude-haiku-5-5" && u.prompt() > longPrompt {
		usd *= 5
	}
	return usd / 1e6, true
}

type request struct {
	agent, run, model string
	usage             usage
}

type Agent struct {
	Name           string
	Runs, Requests int
	Over, Unpriced int
	USD            float64
}

type Options struct {
	Root, Project, Since string
}

func Collect(opts Options) ([]Agent, error) {
	seen := map[string]request{}
	err := filepath.WalkDir(opts.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".jsonl" {
			return nil
		}
		rel, err := filepath.Rel(opts.Root, path)
		if err != nil {
			return err
		}
		folder, _, _ := strings.Cut(rel, string(filepath.Separator))
		if !strings.Contains(folder, opts.Project) {
			return nil
		}
		return readTranscript(path, opts.Since, seen)
	})
	if err != nil {
		return nil, err
	}
	return summarize(seen), nil
}

func agentOf(path string) string {
	raw, err := os.ReadFile(strings.TrimSuffix(path, ".jsonl") + ".meta.json")
	if err != nil {
		return "main"
	}
	var meta struct {
		AgentType string `json:"agentType"`
	}
	if json.Unmarshal(raw, &meta) != nil || meta.AgentType == "" {
		return "unknown"
	}
	return meta.AgentType
}

func readTranscript(path, since string, seen map[string]request) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	agent := agentOf(path)
	reader := bufio.NewReader(file)
	for {
		line, readErr := reader.ReadBytes('\n')
		var entry struct {
			Timestamp string `json:"timestamp"`
			Message   struct {
				ID    string `json:"id"`
				Model string `json:"model"`
				Usage *usage `json:"usage"`
			} `json:"message"`
		}
		if json.Unmarshal(line, &entry) == nil && entry.Message.Usage != nil && entry.Message.ID != "" && entry.Timestamp >= since {
			seen[entry.Message.ID] = request{agent, path, entry.Message.Model, *entry.Message.Usage}
		}
		if readErr == io.EOF {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

func summarize(seen map[string]request) []Agent {
	totals := map[string]*Agent{}
	runs := map[string]bool{}
	for _, r := range seen {
		total := totals[r.agent]
		if total == nil {
			total = &Agent{Name: r.agent}
			totals[r.agent] = total
		}
		if !runs[r.run] {
			runs[r.run] = true
			total.Runs++
		}
		total.Requests++
		if r.usage.prompt() > longPrompt {
			total.Over++
		}
		if usd, ok := cost(r.model, r.usage); ok {
			total.USD += usd
		} else {
			total.Unpriced++
		}
	}
	agents := make([]Agent, 0, len(totals))
	for _, total := range totals {
		agents = append(agents, *total)
	}
	sort.Slice(agents, func(i, j int) bool {
		if agents[i].USD != agents[j].USD {
			return agents[i].USD > agents[j].USD
		}
		return agents[i].Name < agents[j].Name
	})
	return agents
}

func Report(w io.Writer, agents []Agent, maxOver float64) int {
	fmt.Fprintf(w, "%-20s%6s%10s%7s%10s%10s%10s\n", "agent", "runs", "requests", ">100k", "USD", "USD/run", "unpriced")
	total, verdict, code := 0.0, "eval builder: not-checked, no builder requests", 2
	for _, a := range agents {
		share := 100 * float64(a.Over) / float64(a.Requests)
		fmt.Fprintf(w, "%-20s%6d%10d%6.0f%%%10.2f%10.3f%10d\n", a.Name, a.Runs, a.Requests, share, a.USD, a.USD/float64(a.Runs), a.Unpriced)
		total += a.USD
		if a.Name == "builder" {
			result := "pass"
			code = 0
			if share > maxOver {
				result, code = "fail", 1
			}
			verdict = fmt.Sprintf("eval builder: %s, %.0f%% over 100k (max %.0f%%)", result, share, maxOver)
		}
	}
	fmt.Fprintf(w, "total USD %.2f (estimate at API list price)\n%s\n", total, verdict)
	return code
}
