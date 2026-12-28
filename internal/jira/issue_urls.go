package jira

import (
	"net/url"
	"regexp"
	"strings"
)

// ItemReference is the work item that an imported Jira issue became.
type ItemReference struct {
	Key  string
	Path string
}

// IssueURLRewriter points Markdown links to issues of one Jira instance at the
// work items imported from them.
type IssueURLRewriter struct {
	issueURL *regexp.Regexp
	token    *regexp.Regexp
}

const (
	markdownCodePattern = "```(?s:.*?)```|~~~(?s:.*?)~~~|`[^`\\n]*`"
	markdownLinkPattern = `\[((?:\\.|[^\[\]\\]|\[[^\[\]]*\])*)\]\(<?((?:[^()\s<>]|\([^()\s]*\))*)>?((?:\s+"[^"]*")?)\)`

	issueURLTrailingPunctuation = `.,;:!?'*_~`
)

// NewIssueURLRewriter builds a rewriter for the Jira instance at instanceURL.
// It returns nil when instanceURL has no host to match against.
func NewIssueURLRewriter(instanceURL string) *IssueURLRewriter {
	parsed, err := url.Parse(strings.TrimSpace(instanceURL))
	if err != nil || parsed.Host == "" {
		return nil
	}
	base := regexp.QuoteMeta(parsed.Host + strings.TrimRight(parsed.Path, "/"))
	issueURL := `(?i:https?://` + base + `)(?:/jira)?/browse/([A-Za-z][A-Za-z0-9_]*-[0-9]+)\b((?:[?#][^\s<>()\[\]"|` + "`" + `]*)?)`
	return &IssueURLRewriter{
		issueURL: regexp.MustCompile(issueURL),
		token:    regexp.MustCompile(markdownCodePattern + `|` + markdownLinkPattern + `|<` + issueURL + `>|` + issueURL),
	}
}

// Rewrite replaces every link to an issue that resolve knows. URLs shown as
// their own link text become the work item key, other link text is kept, and
// code and unresolved issues stay unchanged.
func (r *IssueURLRewriter) Rewrite(markdown string, resolve func(issueKey string) (ItemReference, bool)) string {
	var out strings.Builder
	last := 0
	for _, match := range r.token.FindAllStringSubmatchIndex(markdown, -1) {
		start, end := match[0], match[1]
		group := func(n int) string {
			if match[2*n] < 0 {
				return ""
			}
			return markdown[match[2*n]:match[2*n+1]]
		}
		replacement := ""
		switch {
		case match[2] >= 0:
			replacement = r.rewriteLink(group(1), group(2), group(3), resolve)
		case match[8] >= 0:
			if ref, ok := resolve(strings.ToUpper(group(4))); ok {
				replacement = ref.markdown()
			}
		case match[12] >= 0:
			if end < len(markdown) && strings.IndexByte("/-", markdown[end]) >= 0 {
				continue
			}
			if ref, ok := resolve(strings.ToUpper(group(6))); ok {
				end -= trailingPunctuation(group(7))
				replacement = ref.markdown()
			}
		}
		if replacement == "" {
			continue
		}
		out.WriteString(markdown[last:start])
		out.WriteString(replacement)
		last = end
	}
	if last == 0 {
		return markdown
	}
	out.WriteString(markdown[last:])
	return out.String()
}

func (r *IssueURLRewriter) rewriteLink(label, destination, title string, resolve func(string) (ItemReference, bool)) string {
	match := r.issueURL.FindStringSubmatch(destination)
	if len(match) == 0 || match[0] != destination {
		return ""
	}
	ref, ok := resolve(strings.ToUpper(match[1]))
	if !ok {
		return ""
	}
	label = r.issueURL.ReplaceAllStringFunc(label, func(issueURL string) string {
		parts := r.issueURL.FindStringSubmatch(issueURL)
		trailing := issueURL[len(issueURL)-trailingPunctuation(parts[2]):]
		if labelRef, ok := resolve(strings.ToUpper(parts[1])); ok {
			return labelRef.Key + trailing
		}
		return issueURL
	})
	return "[" + label + "](" + ref.Path + title + ")"
}

func (r ItemReference) markdown() string {
	return "[" + r.Key + "](" + r.Path + ")"
}

func trailingPunctuation(urlSuffix string) int {
	return len(urlSuffix) - len(strings.TrimRight(urlSuffix, issueURLTrailingPunctuation))
}
