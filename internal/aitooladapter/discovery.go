package aitooladapter

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"windshift/internal/aitools"
	"windshift/internal/llm"
)

// DiscoverToolName is the chat-only tool that surfaces the deferred catalog.
// General chat starts with the small default catalog and loads specialist
// tools on demand, so routine questions do not pay for every tool schema.
const DiscoverToolName = "search_tools"

const (
	discoverDefaultLimit = 8
	discoverMaxLimit     = 20
)

var discoverToolDefinition = llm.ToolDefinition{
	Type: "function",
	Function: llm.FunctionDef{
		Name:        DiscoverToolName,
		Description: "Find additional Windshift tools for delivery reports and booked time, worklogs, QA evidence, support queues, saved collections, item history, actions, and related workflows. Matching tools become available on your next turn.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"query":{"type":"string","description":"What you need to do, for example \"booked time by person for a sprint\""},"limit":{"type":"integer","description":"Maximum tools to return (default 8, maximum 20)"}},"required":["query"]}`),
	},
}

type discoverArgs struct {
	Query string `json:"query"`
	Limit int    `json:"limit,omitempty"`
}

// DiscoveringExecutor exposes the default catalog plus the deferred tools the
// model has discovered this run. Discovery state is per run: a new turn starts
// from the small catalog again.
type DiscoveringExecutor struct {
	runner   entryRunner
	base     []aitools.Entry
	deferred []aitools.Entry
	byName   map[string]aitools.Entry
	enabled  []aitools.Entry
}

// NewDiscoveringExecutor admits base immediately and makes deferred available
// through search_tools.
func NewDiscoveringExecutor(env *aitools.Env, base, deferred []aitools.Entry) *DiscoveringExecutor {
	executor := &DiscoveringExecutor{
		runner:   newEntryRunner(env),
		base:     admitted(base, env.Source),
		deferred: admitted(deferred, env.Source),
		byName:   make(map[string]aitools.Entry, len(deferred)),
	}
	for _, entry := range executor.deferred {
		executor.byName[entry.Name] = entry
	}
	return executor
}

func admitted(entries []aitools.Entry, source string) []aitools.Entry {
	out := make([]aitools.Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.AvailableFor(source) {
			out = append(out, entry)
		}
	}
	return out
}

// Tools returns the catalog for the next provider round: the default tools,
// everything discovered so far, and the discovery tool.
func (e *DiscoveringExecutor) Tools() []llm.ToolDefinition {
	out := make([]llm.ToolDefinition, 0, len(e.base)+len(e.enabled)+1)
	out = append(out, BuildTools(e.base)...)
	out = append(out, BuildTools(e.enabled)...)
	out = append(out, discoverToolDefinition)
	return out
}

// Execute dispatches an admitted tool, the discovery tool, or reports that the
// name is not available to this turn.
func (e *DiscoveringExecutor) Execute(ctx context.Context, name, arguments string) (string, error) {
	if name == DiscoverToolName {
		return e.discover(arguments)
	}
	for _, entry := range e.base {
		if entry.Name == name {
			return e.runner.run(ctx, entry, arguments)
		}
	}
	for _, entry := range e.enabled {
		if entry.Name == name {
			return e.runner.run(ctx, entry, arguments)
		}
	}
	return `{"error":"tool is not available; call search_tools to find it"}`, nil //nolint:nilerr // Preserve recoverable tool-result semantics.
}

func (e *DiscoveringExecutor) discover(arguments string) (string, error) {
	var args discoverArgs
	if err := json.Unmarshal([]byte(arguments), &args); err != nil {
		return `{"error":"invalid arguments"}`, nil //nolint:nilerr // Preserve recoverable tool-result semantics.
	}
	matches, total := e.search(args.Query, args.Limit)
	tools := make([]map[string]string, 0, len(matches))
	for _, entry := range matches {
		tools = append(tools, map[string]string{"name": entry.Name, "description": entry.Description})
	}
	note := "These tools are available now; call them directly."
	switch {
	case total == 0:
		note = "No tool matched. Try terms such as delivery, worklog, time totals, QA, queue, collection, history, or actions."
	case total > len(matches):
		note = "These tools are available now. Narrow the query to find the rest."
	}
	body, err := json.Marshal(map[string]any{"tools": tools, "returned": len(matches), "total": total, "note": note})
	if err != nil {
		return "", fmt.Errorf("marshal discovered tools: %w", err)
	}
	return string(body), nil
}

// discoverStopwords carry no selection signal; a query of only stopwords does
// not match anything. Comparison words such as "vs" join them so a question
// like "what is done vs open" keeps only the terms that name tools.
var discoverStopwords = map[string]bool{
	"a": true, "an": true, "and": true, "are": true, "by": true, "do": true,
	"for": true, "from": true, "how": true, "i": true, "in": true, "is": true,
	"it": true, "me": true, "my": true, "of": true, "on": true, "or": true,
	"our": true, "show": true, "that": true, "the": true, "this": true,
	"to": true, "versus": true, "vs": true, "was": true, "what": true,
	"which": true, "who": true, "with": true,
}

// discoverSynonyms lets a natural question reach the tool vocabulary:
// "sprint" finds iteration tools, "ticket" finds item tools, "booked time
// by person" finds worklog and effort reports, and done/open wording finds
// the sprint, milestone, and completion readers.
var discoverSynonyms = map[string][]string{
	"automation": {"action", "automation"},
	"booking":    {"booked", "worklog", "time"},
	"booked":     {"booked", "worklog", "time", "minutes"},
	"completed":  {"completed", "complete", "completion"},
	"delivery":   {"delivery", "effort", "outcome", "completion"},
	"done":       {"done", "complete", "completed", "completion", "progress"},
	"effort":     {"effort", "booked", "time", "minutes", "estimate"},
	"evidence":   {"evidence", "comment", "test", "result", "scm", "link"},
	"hours":      {"minutes", "time", "worklog", "booked"},
	"iteration":  {"iteration", "sprint"},
	"left":       {"remaining", "incomplete", "progress"},
	"open":       {"open", "remaining", "incomplete", "progress", "total"},
	"people":     {"person", "contributor", "user", "member"},
	"person":     {"person", "contributor", "user", "member"},
	"progress":   {"progress", "completion", "percent", "remaining"},
	"qa":         {"test", "qa", "result", "coverage"},
	"remaining":  {"remaining", "incomplete", "open", "progress"},
	"sprint":     {"iteration", "sprint"},
	"task":       {"item", "task"},
	"ticket":     {"item", "task", "ticket"},
	"time":       {"time", "worklog", "booked", "minutes"},
	"worklog":    {"worklog", "time", "booked", "entry"},
}

// search matches case-insensitive query terms against tool names and
// descriptions and admits the matches. A term can match directly or through a
// synonym, and any matching term is enough: natural questions include words a
// tool description does not, so requiring every word would reject useful
// matches. Results rank by distinct terms covered before raw hit counts, so
// "booked time by person for a sprint" reaches the effort report even though
// tools whose names contain "time" or "worklog" produce more literal hits.
func (e *DiscoveringExecutor) search(query string, limit int) (matches []aitools.Entry, total int) {
	if limit <= 0 {
		limit = discoverDefaultLimit
	}
	limit = min(limit, discoverMaxLimit)
	terms := make([]string, 0, 8)
	for _, term := range strings.Fields(strings.ToLower(strings.TrimSpace(query))) {
		if !discoverStopwords[term] {
			terms = append(terms, term)
		}
	}
	if len(terms) == 0 {
		return nil, 0
	}

	type scored struct {
		entry        aitools.Entry
		matchedTerms int
		nameHits     int
		description  int
	}
	candidates := make([]scored, 0, len(e.deferred))
	for _, entry := range e.deferred {
		name := strings.ToLower(entry.Name)
		description := strings.ToLower(entry.Description)
		match := scored{entry: entry}
		for _, term := range terms {
			bestName, bestDescription := 0, 0
			for _, variant := range append([]string{term}, discoverSynonyms[term]...) {
				bestName = max(bestName, strings.Count(name, variant))
				bestDescription = max(bestDescription, strings.Count(description, variant))
			}
			if bestName > 0 || bestDescription > 0 {
				match.matchedTerms++
				match.nameHits += bestName
				match.description += min(bestDescription, 3)
			}
		}
		if match.matchedTerms > 0 {
			candidates = append(candidates, match)
		}
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		a, b := candidates[i], candidates[j]
		if a.matchedTerms != b.matchedTerms {
			return a.matchedTerms > b.matchedTerms
		}
		if a.nameHits != b.nameHits {
			return a.nameHits > b.nameHits
		}
		if a.description != b.description {
			return a.description > b.description
		}
		return a.entry.Name < b.entry.Name
	})
	total = len(candidates)
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}

	matches = make([]aitools.Entry, 0, len(candidates))
	for _, candidate := range candidates {
		if !e.isEnabled(candidate.entry.Name) {
			e.enabled = append(e.enabled, candidate.entry)
		}
		matches = append(matches, candidate.entry)
	}
	return matches, total
}

func (e *DiscoveringExecutor) isEnabled(name string) bool {
	for _, entry := range e.enabled {
		if entry.Name == name {
			return true
		}
	}
	return false
}
