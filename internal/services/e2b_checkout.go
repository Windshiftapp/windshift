package services

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"

	"windshift/internal/repoprep"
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
	// The workspace layout and branch choice are shared with the in-process
	// runner so the two cannot drift on where a repo lands or what it pushes.
	layout := repoprep.PlanWorkspace(slugsOf(repos))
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
	// write_config replaces whatever sits at <dir>/ws.toml — including a file
	// or symlink the repository shipped — via a temp file and rename. It runs
	// only after a checkout, so a repo-authored ws.toml can never win over the
	// managed one and redirect the agent.
	b.WriteString("write_config() {\n")
	b.WriteString("  dir=$1\n")
	b.WriteString("  tmp=\"$dir/.windshift-ws.toml\"\n")
	b.WriteString("  rm -f \"$tmp\"\n")
	b.WriteString("  cat > \"$tmp\" << 'WINDSHIFT_WS_CONFIG'\n")
	b.WriteString(config)
	b.WriteString("WINDSHIFT_WS_CONFIG\n")
	b.WriteString("  chmod 644 \"$tmp\"\n")
	b.WriteString("  mv -f \"$tmp\" \"$dir/ws.toml\"\n")
	b.WriteString("}\n")
	fmt.Fprintf(&b, "mkdir -p %s\n", shellQuote(e2bWorkspaceRoot))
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
		if layout.Multi {
			dest = e2bWorkspaceRoot + "/" + layout.Subdirs[i]
		}
		review := repo.ReadOnly || repo.ReviewHeadSHA != ""
		branch, push := repoprep.CheckoutBranch(runID, review, repo.ContinueBranch)
		baseRef := repo.BaseRef
		if baseRef == "" {
			baseRef = "main"
		}
		fmt.Fprintf(&b, "if [ ! -d %s/.git ]; then\n", shellQuote(dest))
		if repo.ContinueBranch != "" || repo.ReviewHeadSHA != "" || len(repo.ReviewFetchRefs) > 0 {
			fmt.Fprintf(&b, "  git clone %s %s\n", shellQuote(proxy), shellQuote(dest))
		} else {
			fmt.Fprintf(&b, "  git clone --branch %s --single-branch %s %s\n", shellQuote(baseRef), shellQuote(proxy), shellQuote(dest))
		}
		for _, ref := range repo.ReviewFetchRefs {
			fmt.Fprintf(&b, "  git -C %s fetch origin %s\n", shellQuote(dest), shellQuote(ref))
		}
		if repo.ContinueBranch != "" {
			fmt.Fprintf(&b, "  git -C %s fetch origin %s\n", shellQuote(dest), shellQuote(repo.ContinueBranch))
		}
		switch {
		case repo.ReviewHeadSHA != "":
			fmt.Fprintf(&b, "  git -C %s checkout -B %s %s\n", shellQuote(dest), shellQuote(branch), shellQuote(repo.ReviewHeadSHA))
		case repo.ContinueBranch != "":
			fmt.Fprintf(&b, "  git -C %s checkout -B %s %s\n", shellQuote(dest), shellQuote(branch), shellQuote("origin/"+repo.ContinueBranch))
		default:
			fmt.Fprintf(&b, "  git -C %s checkout -B %s\n", shellQuote(dest), shellQuote(branch))
		}
		fmt.Fprintf(&b, "  git -C %s rev-parse HEAD > %s\n", shellQuote(dest), shellQuote(dest+"/.windshift-base"))
		b.WriteString("fi\n")
		// After the checkout, so a repository-provided ws.toml cannot win.
		fmt.Fprintf(&b, "write_config %s\n", shellQuote(dest))
		fmt.Fprintf(&b, "base=$(cat %s)\n", shellQuote(dest+"/.windshift-base"))
		fmt.Fprintf(&b, "printf '{\"slug\":%%s,\"path\":%%s,\"branch\":%%s,\"base_commit\":\"%%s\",\"push\":%t}\\n' %s %s %s \"$base\"\n",
			push, shellSingleJSON(repo.Slug), shellSingleJSON(dest), shellSingleJSON(branch))
		plan.Repos = append(plan.Repos, e2bCheckoutRepo{Slug: repo.Slug, Path: dest, Branch: branch, Push: push, BaseRef: baseRef})
	}
	if layout.Multi {
		// The agent's cwd is the workspace root; pin its config after every
		// checkout so nothing a repo ships can shadow it.
		fmt.Fprintf(&b, "write_config %s\n", shellQuote(e2bWorkspaceRoot))
	}
	plan.Script = b.String()
	return plan, nil
}

// shellQuote returns value as a single-quoted POSIX shell word. Unlike
// strconv.Quote, single quotes stop $, `, and \ expansion, so a ref, slug, or
// path is passed to the command verbatim and cannot change it.
func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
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
		fmt.Fprintf(&b, "path=%s\nbranch=%s\nbase=%s\n", shellQuote(repo.Path), shellQuote(repo.Branch), shellQuote(repo.BaseCommit))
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
