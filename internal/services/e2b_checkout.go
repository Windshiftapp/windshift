package services

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

const e2bWorkspaceRoot = "/tmp/windshift-workspace"

// e2bCheckoutPlan is the shell the controller runs inside the sandbox before
// it starts windshift-agent. The script does not contain the run token; git
// asks GIT_ASKPASS, which prints WS_TOKEN from the process environment.
type e2bCheckoutPlan struct {
	Script  string
	WorkDir string
	Repos   []e2bCheckoutRepo
}

type e2bCheckoutRepo struct {
	Slug    string
	Path    string
	Branch  string
	Push    bool
	BaseRef string
}

func planE2BCheckout(apiBase string, runID int, spec JobSpec, env map[string]string) (e2bCheckoutPlan, error) {
	repos := spec.Repos
	if len(repos) == 0 && spec.Repo != nil {
		repos = []JobRepo{*spec.Repo}
	}
	plan := e2bCheckoutPlan{WorkDir: e2bWorkspaceRoot}
	if len(repos) == 0 {
		return plan, nil
	}
	config, err := sandboxWSConfigText(env)
	if err != nil {
		return e2bCheckoutPlan{}, err
	}
	dirs := repoWorkspaceDirNames(slugsOf(repos))
	var b strings.Builder
	b.WriteString("set -eu\n")
	b.WriteString("askpass=/tmp/windshift-git-askpass\n")
	b.WriteString("cat > \"$askpass\" << 'EOF'\n")
	b.WriteString("#!/bin/sh\n")
	b.WriteString("case \"$1\" in\n")
	b.WriteString("  *Username*) printf '%s\\n' \"x-access-token\" ;;\n")
	b.WriteString("  *) printf '%s\\n' \"$WS_TOKEN\" ;;\n")
	b.WriteString("esac\n")
	b.WriteString("EOF\n")
	b.WriteString("chmod 700 \"$askpass\"\n")
	b.WriteString("export GIT_ASKPASS=\"$askpass\"\n")
	b.WriteString("export GIT_TERMINAL_PROMPT=0\n")
	fmt.Fprintf(&b, "mkdir -p %s\n", strconv.Quote(e2bWorkspaceRoot))
	fmt.Fprintf(&b, "cat > %s << 'EOF'\n%sEOF\n", strconv.Quote(e2bWorkspaceRoot+"/ws.toml"), config)
	for i, repo := range repos {
		owner, name, ok := splitSlug(repo.Slug)
		if !ok {
			return e2bCheckoutPlan{}, fmt.Errorf("e2b checkout: bad repo slug %q", repo.Slug)
		}
		proxy, err := url.JoinPath(strings.TrimRight(apiBase, "/"), "git-proxy", strconv.Itoa(repo.WorkspaceID), owner, name)
		if err != nil {
			return e2bCheckoutPlan{}, err
		}
		dest := e2bWorkspaceRoot
		if len(repos) > 1 {
			dest = e2bWorkspaceRoot + "/" + dirs[i]
		}
		branch := fmt.Sprintf("agent-runs/run-%d", runID)
		push := !repo.ReadOnly
		if repo.ReadOnly {
			branch = ""
		}
		if repo.ContinueBranch != "" && !repo.ReadOnly {
			branch = repo.ContinueBranch
		}
		baseRef := repo.BaseRef
		if baseRef == "" {
			baseRef = "main"
		}
		fmt.Fprintf(&b, "if [ ! -d %s/.git ]; then\n", strconv.Quote(dest))
		if repo.ContinueBranch != "" || repo.ReviewHeadSHA != "" || len(repo.ReviewFetchRefs) > 0 {
			fmt.Fprintf(&b, "  git clone %s %s\n", strconv.Quote(proxy), strconv.Quote(dest))
		} else {
			fmt.Fprintf(&b, "  git clone --branch %s --single-branch %s %s\n", strconv.Quote(baseRef), strconv.Quote(proxy), strconv.Quote(dest))
		}
		for _, ref := range repo.ReviewFetchRefs {
			fmt.Fprintf(&b, "  git -C %s fetch origin %s\n", strconv.Quote(dest), strconv.Quote(ref))
		}
		if repo.ContinueBranch != "" {
			fmt.Fprintf(&b, "  git -C %s fetch origin %s\n", strconv.Quote(dest), strconv.Quote(repo.ContinueBranch))
		}
		if repo.ReviewHeadSHA != "" {
			fmt.Fprintf(&b, "  git -C %s checkout --detach %s\n", strconv.Quote(dest), strconv.Quote(repo.ReviewHeadSHA))
		} else if repo.ContinueBranch != "" {
			fmt.Fprintf(&b, "  git -C %s checkout -B %s %s\n", strconv.Quote(dest), strconv.Quote(repo.ContinueBranch), strconv.Quote("origin/"+repo.ContinueBranch))
		} else if !repo.ReadOnly {
			fmt.Fprintf(&b, "  git -C %s checkout -B %s\n", strconv.Quote(dest), strconv.Quote(branch))
		}
		fmt.Fprintf(&b, "  git -C %s rev-parse HEAD > %s\n", strconv.Quote(dest), strconv.Quote(dest+"/.windshift-base"))
		b.WriteString("fi\n")
		fmt.Fprintf(&b, "cat > %s << 'EOF'\n%sEOF\n", strconv.Quote(dest+"/ws.toml"), config)
		fmt.Fprintf(&b, "base=$(cat %s)\n", strconv.Quote(dest+"/.windshift-base"))
		fmt.Fprintf(&b, "printf '{\"slug\":%%s,\"path\":%%s,\"branch\":%%s,\"base_commit\":\"%%s\",\"push\":%t}\\n' %s %s %s \"$base\"\n",
			push, shellSingleJSON(repo.Slug), shellSingleJSON(dest), shellSingleJSON(branch))
		plan.Repos = append(plan.Repos, e2bCheckoutRepo{Slug: repo.Slug, Path: dest, Branch: branch, Push: push, BaseRef: baseRef})
	}
	plan.Script = b.String()
	return plan, nil
}

func shellSingleJSON(value string) string {
	raw, _ := json.Marshal(value)
	return "'" + strings.ReplaceAll(string(raw), "'", `'\''`) + "'"
}

func slugsOf(repos []JobRepo) []string {
	out := make([]string, len(repos))
	for i, repo := range repos {
		out[i] = repo.Slug
	}
	return out
}

type e2bPreparedRepo struct {
	Slug       string `json:"slug"`
	Path       string `json:"path"`
	Branch     string `json:"branch"`
	BaseCommit string `json:"base_commit"`
	Push       bool   `json:"push"`
}

func parseE2BCheckoutOutput(stdout string) ([]e2bPreparedRepo, error) {
	var repos []e2bPreparedRepo
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "{") {
			continue
		}
		var repo e2bPreparedRepo
		if err := json.Unmarshal([]byte(line), &repo); err != nil {
			return nil, fmt.Errorf("e2b checkout: decode output: %w", err)
		}
		repos = append(repos, repo)
	}
	if len(repos) == 0 {
		return nil, fmt.Errorf("e2b checkout: empty output")
	}
	return repos, nil
}

func e2bPushScript(repos []e2bPreparedRepo) string {
	var b strings.Builder
	b.WriteString("set -eu\n")
	b.WriteString("export GIT_ASKPASS=/tmp/windshift-git-askpass\n")
	b.WriteString("export GIT_TERMINAL_PROMPT=0\n")
	for _, repo := range repos {
		if !repo.Push || repo.Branch == "" {
			fmt.Fprintf(&b, "printf '{\"slug\":%%s,\"skipped\":true}\\n' %s\n", shellSingleJSON(repo.Slug))
			continue
		}
		fmt.Fprintf(&b, "path=%s\nbranch=%s\nbase=%s\n", strconv.Quote(repo.Path), strconv.Quote(repo.Branch), strconv.Quote(repo.BaseCommit))
		b.WriteString("head=$(git -C \"$path\" rev-parse HEAD)\n")
		b.WriteString("if [ \"$head\" = \"$base\" ]; then\n")
		fmt.Fprintf(&b, "  printf '{\"slug\":%%s,\"skipped\":true,\"base_commit\":\"%%s\"}\\n' %s \"$base\"\n", shellSingleJSON(repo.Slug))
		b.WriteString("else\n")
		b.WriteString("  git -C \"$path\" push origin \"$branch\"\n")
		b.WriteString("  head=$(git -C \"$path\" rev-parse HEAD)\n")
		fmt.Fprintf(&b, "  printf '{\"slug\":%%s,\"branch\":\"%%s\",\"head\":\"%%s\",\"base_commit\":\"%%s\"}\\n' %s \"$branch\" \"$head\" \"$base\"\n", shellSingleJSON(repo.Slug))
		b.WriteString("fi\n")
	}
	return b.String()
}
