package markdown

import (
	"regexp"
	"strconv"
	"strings"
)

// pageLinkPattern matches the sanitized anchor form of a page link, i.e. the
// HTML produced by Render for `[text](page:123)`. Render's destination policy
// guarantees the href is exactly the page scheme with a numeric ID, and
// bluemonday escapes attribute values, so the strict shape below is the only
// shape that can occur.
var pageLinkPattern = regexp.MustCompile(`(?is)<a\b[^>]*\bhref="page:(\d+)"[^>]*>(.*?)</a>`)

// RewritePageLinks rewrites sanitized HTML anchors whose destination is a
// page link (href="page:<id>") using resolve. Resolvable links get their href
// replaced; unresolvable ones are stripped to their link text so no dead or
// existence-leaking anchor survives. Everything else passes through
// unchanged. Resolve may be called more than once per link.
func RewritePageLinks(html string, resolve func(pageID int) (href string, ok bool)) string {
	if html == "" || resolve == nil || !strings.Contains(strings.ToLower(html), `href="page:`) {
		return html
	}
	return pageLinkPattern.ReplaceAllStringFunc(html, func(match string) string {
		parts := pageLinkPattern.FindStringSubmatch(match)
		if parts == nil {
			return match
		}
		pageID, err := strconv.Atoi(parts[1])
		if err != nil {
			return parts[2]
		}
		href, ok := resolve(pageID)
		if !ok {
			return parts[2]
		}
		return `<a href="` + href + `">` + parts[2] + `</a>`
	})
}

// markdownPageLinkPattern matches markdown links with a page destination:
// optional angle brackets, surrounding whitespace, an optional title, and
// common entity spellings of the scheme. Link labels may contain escaped
// characters, newlines, or one nested bracket pair.
var markdownPageLinkPattern = regexp.MustCompile(`(?is)\[((?:\\.|[^\[\]\\]|\[(?:\\.|[^\[\]\\])*\])*)\]\(\s*(?:<\s*(?:page|&#0*112;age|&#[xX]0*70;age):(\d+)\s*>|(?:page|&#0*112;age|&#[xX]0*70;age):(\d+))(?:\s+(?:"[^"]*"|'[^']*'|\([^)]*\)))?\s*\)`)

// markdownPageDestinationPattern is the fail-closed fallback for links whose
// label is too deeply nested for the patterned rewrite. It strips only the
// page destination, never leaving an id in the raw markdown.
var markdownPageDestinationPattern = regexp.MustCompile(`(?i)\]\(\s*(?:<\s*(?:page|&#0*112;age|&#[xX]0*70;age):\d+\s*>|(?:page|&#0*112;age|&#[xX]0*70;age):\d+)(?:\s+(?:"[^"]*"|'[^']*'|\([^)]*\)))?\s*\)`)

// markdownPageDefinitionPattern matches reference-style link definitions whose
// destination is an internal page. Removing the definition keeps the id out of
// the raw markdown; any remaining reference is plain text, not a page link.
var markdownPageDefinitionPattern = regexp.MustCompile(`(?im)^[ \t]{0,3}\[[^\]\n]+\]:[ \t]*(?:<[ \t]*(?:page|&#0*112;age|&#[xX]0*70;age):\d+[ \t]*>|(?:page|&#0*112;age|&#[xX]0*70;age):\d+)(?:[ \t]+(?:"[^"]*"|'[^']*'|\([^)]*\)))?[ \t]*(?:\r?\n|$)`)

// markdownPageAutolinkPattern matches autolinked page destinations.
var markdownPageAutolinkPattern = regexp.MustCompile(`(?i)<page:\d+>`)

// RewritePageLinksInMarkdown rewrites markdown page links the same way
// RewritePageLinks rewrites their sanitized HTML form: resolvable links get
// their destination replaced, unresolvable ones degrade to plain link text so
// no dead or existence-leaking anchor survives. Markdown-level rewriting is
// what portal surfaces that render the raw markdown through the shared
// read-only editor need — the readonly pipeline renders markdown structure
// and treats raw HTML as inert text.
func RewritePageLinksInMarkdown(md string, resolve func(pageID int) (href string, ok bool)) string {
	if md == "" || resolve == nil {
		return md
	}
	md = markdownPageLinkPattern.ReplaceAllStringFunc(md, func(match string) string {
		parts := markdownPageLinkPattern.FindStringSubmatch(match)
		if parts == nil {
			return match
		}
		rawID := parts[2]
		if rawID == "" {
			rawID = parts[3]
		}
		pageID, err := strconv.Atoi(rawID)
		if err != nil {
			return parts[1]
		}
		href, ok := resolve(pageID)
		if !ok {
			return parts[1]
		}
		return "[" + parts[1] + "](" + href + ")"
	})
	md = markdownPageDestinationPattern.ReplaceAllString(md, "]")
	md = markdownPageDefinitionPattern.ReplaceAllString(md, "")
	return markdownPageAutolinkPattern.ReplaceAllString(md, "")
}
