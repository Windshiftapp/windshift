package scm

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"windshift/internal/models"
	"windshift/internal/repository"
	"windshift/internal/utils"
)

const (
	AccessAllowed      = "allowed"
	AccessDenied       = "denied"
	AccessUnknown      = "unknown"
	WebhookUnavailable = "unavailable"
	NoWebhookCallback  = "no_callback"
)

// SetWebhookBaseURL uses the configured callback, never the incoming request host.
func (s *IssueSyncService) SetWebhookBaseURL(raw string) {
	s.callbackAvailable = false
	u, err := url.Parse(raw)
	if err != nil || utils.ValidateHTTPBaseURL(raw) != nil || u.User != nil || u.RawQuery != "" {
		return
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	ip := net.ParseIP(host)
	s.callbackAvailable = host != "" && host != "localhost" && !strings.HasSuffix(host, ".localhost") && (ip == nil || utils.IsPublicDestination(ip))
}

type issueSyncTarget struct {
	connectionID     int
	name, externalID string
}

func (s *IssueSyncService) syncTarget(ctx context.Context, workspaceID, repositoryID int) (issueSyncTarget, error) {
	var target issueSyncTarget
	var kind models.SCMProviderType
	err := s.db.QueryRowContext(ctx, `
		SELECT wr.repository_name, wr.repository_external_id, wsc.id, sp.provider_type
		FROM workspace_repositories wr
		JOIN workspace_scm_connections wsc ON wsc.id = wr.workspace_scm_connection_id
		JOIN scm_providers sp ON sp.id = wsc.scm_provider_id
		WHERE wr.id = ? AND wsc.workspace_id = ? AND wr.is_active AND `+repository.SCMConnectionUsableSQL+`
	`, repositoryID, workspaceID).Scan(&target.name, &target.externalID, &target.connectionID, &kind)
	if errors.Is(err, sql.ErrNoRows) {
		return target, invalidSyncField("workspace_repository_id", "select an active repository and enabled connection in this workspace")
	}
	if err != nil {
		return target, err
	}
	if kind != models.SCMProviderTypeGitHub && kind != models.SCMProviderTypeGitea {
		return target, unsupportedIssueSync()
	}
	return target, nil
}

// PreflightIssueSync checks only the selected workspace connection. It does not
// require a complete workflow mapping or create a config, issue or webhook.
func (s *IssueSyncService) PreflightIssueSync(ctx context.Context, workspaceID int, req models.IssueSyncConfigRequest) (*models.IssueSyncCapabilities, error) {
	target, err := s.syncTarget(ctx, workspaceID, req.WorkspaceRepositoryID)
	if err != nil {
		return nil, err
	}
	return s.checkSyncAccess(ctx, target, req)
}

func (s *IssueSyncService) checkSyncAccess(ctx context.Context, target issueSyncTarget, req models.IssueSyncConfigRequest) (*models.IssueSyncCapabilities, error) {
	provider, err := s.issueProvider(ctx, target.connectionID)
	if err != nil {
		return nil, err
	}
	return s.probeSyncAccess(ctx, provider, target, req.ReverseStatusMapping, req.SyncComments)
}

func unsupportedIssueSync() error {
	return invalidSyncField("connection", "issue sync supports GitHub and Forgejo/Gitea repositories only")
}

type issueAccessProvider interface {
	issueAccess(context.Context, issueSyncTarget, bool) (*models.IssueSyncCapabilities, error)
}

func (s *IssueSyncService) probeSyncAccess(ctx context.Context, p IssueProvider, target issueSyncTarget, reverse string, comments bool) (*models.IssueSyncCapabilities, error) {
	checker, ok := p.(issueAccessProvider)
	if !ok {
		return nil, unsupportedIssueSync()
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var mapping map[string]string
	if reverse != "" && json.Unmarshal([]byte(reverse), &mapping) != nil {
		return nil, invalidSyncField("reverse_status_mapping", "invalid status mapping")
	}
	result, err := checker.issueAccess(ctx, target, s.callbackAvailable)
	if err != nil {
		return nil, err
	}
	if result.IssueWrite == AccessDenied && (comments || len(mapping) > 0) {
		return nil, invalidSyncField("connection", "grant issue write access or clear reverse status mappings and turn off comment sync for import only")
	}
	return result, nil
}

type issueRepoAccess struct {
	ID          json.Number     `json:"id"`
	FullName    string          `json:"full_name"`
	HasIssues   *bool           `json:"has_issues"`
	Archived    bool            `json:"archived"`
	Private     bool            `json:"private"`
	Permissions map[string]bool `json:"permissions"`
}

func (g *GitHubProvider) issueAccess(ctx context.Context, target issueSyncTarget, callback bool) (*models.IssueSyncCapabilities, error) {
	if err := g.ensureInstallationToken(ctx); err != nil || g.accessToken == "" {
		return nil, invalidSyncField("connection", "check the GitHub App installation or reconnect the workspace account")
	}
	if perms := g.installationPermissions; perms != nil && perms["issues"] != "read" && perms["issues"] != "write" {
		return nil, invalidSyncField("connection", "grant the GitHub App permission to read issues and approve the updated installation")
	}
	return g.probeRepository(ctx, g.baseURL+"/repos/", target, callback, true, g.installationPermissions)
}

func (g *GiteaProvider) issueAccess(ctx context.Context, target issueSyncTarget, callback bool) (*models.IssueSyncCapabilities, error) {
	return g.probeRepository(ctx, g.apiURL("/repos/"), target, callback, false, nil)
}

func issueAccessError(err error, resource string) error {
	switch {
	case errors.Is(err, ErrRateLimited):
		return err
	case errors.Is(err, ErrInvalidCredentials):
		return invalidSyncField("connection", "reconnect the workspace account or replace the invalid access token")
	case errors.Is(err, ErrForbidden), errors.Is(err, ErrNotFound):
		return invalidSyncField("connection", "the access token cannot read "+resource+"; check repository selection and token permissions")
	default:
		return invalidSyncField("connection", "could not check "+resource+"; check the provider URL and availability, then retry")
	}
}

// A successful issues listing proves read access. A repository role alone
// cannot establish the scopes of a fine-grained token.
func (b *baseProvider) probeRepository(ctx context.Context, base string, target issueSyncTarget, callback, github bool, installation map[string]string) (*models.IssueSyncCapabilities, error) {
	owner, repoName, ok := utils.SplitRepositoryPath(target.name)
	if !ok || strings.Contains(owner, "/") || owner == "." || owner == ".." || repoName == "." || repoName == ".." {
		return nil, invalidSyncField("workspace_repository_id", "select a linked owner/repository")
	}
	endpoint := base + url.PathEscape(owner) + "/" + url.PathEscape(repoName)
	var repo issueRepoAccess
	headers, err := b.doJSONWithHeaders(ctx, http.MethodGet, endpoint, http.NoBody, http.StatusOK, &repo)
	forgejoMetadataDenied := !github && errors.Is(err, ErrForbidden)
	if err != nil && !forgejoMetadataDenied {
		return nil, issueAccessError(err, "the repository")
	}
	if (repo.FullName != "" && !strings.EqualFold(repo.FullName, target.name)) || (repo.ID != "" && repo.ID.String() != target.externalID) {
		return nil, invalidSyncField("workspace_repository_id", "the repository no longer matches the link; check the repository in Source Control")
	}
	if repo.HasIssues != nil && !*repo.HasIssues {
		return nil, invalidSyncField("connection", "enable the repository issue tracker before syncing issues")
	}
	limit := "limit=1"
	issues := "type=issues&state=all&limit=1"
	if github {
		limit = "per_page=1"
		issues = "state=all&per_page=1"
	}
	var rows []struct{}
	issueHeaders, err := b.doJSONWithHeaders(ctx, http.MethodGet, endpoint+"/issues?"+issues, http.NoBody, http.StatusOK, &rows)
	if err != nil {
		return nil, issueAccessError(err, "issues")
	}
	if issueHeaders.Values("X-OAuth-Scopes") != nil {
		headers = issueHeaders
	}
	write, hook := repo.grants(github, installation, headers)
	if !callback {
		hook = NoWebhookCallback
	} else if hook == AccessUnknown {
		err = b.doJSON(ctx, http.MethodGet, endpoint+"/hooks?"+limit, http.NoBody, http.StatusOK, nil)
		if errors.Is(err, ErrForbidden) || errors.Is(err, ErrNotFound) || errors.Is(err, ErrInvalidCredentials) {
			hook = AccessDenied
		} else if err != nil {
			hook = WebhookUnavailable
		}
	}
	return &models.IssueSyncCapabilities{IssueRead: true, IssueWrite: write, Webhook: hook}, nil
}

func (r issueRepoAccess) grants(github bool, installation map[string]string, headers http.Header) (write, hook string) {
	write, hook = AccessUnknown, AccessUnknown
	if installation != nil {
		write, hook = AccessDenied, AccessDenied
		if installation["issues"] == "write" {
			write = AccessAllowed
		}
		if installation["repository_hooks"] == "write" {
			hook = AccessAllowed
		}
	} else if values := headers.Values("X-OAuth-Scopes"); values != nil {
		scopes := map[string]bool{}
		for _, v := range strings.Split(strings.Join(values, ","), ",") {
			scopes[strings.TrimSpace(v)] = true
		}
		write, hook = AccessDenied, AccessDenied
		if github {
			if scopes["repo"] || (!r.Private && scopes["public_repo"]) {
				write, hook = AccessAllowed, AccessAllowed
			}
			if scopes["admin:repo_hook"] {
				hook = AccessAllowed
			}
		} else {
			if scopes["all"] || scopes["write:issue"] {
				write = AccessAllowed
			}
			if scopes["all"] || scopes["write:repository"] {
				hook = AccessAllowed
			}
		}
	}
	if installation == nil {
		if push, known := r.Permissions["push"]; known && !push && !r.Permissions["admin"] && !r.Permissions["maintain"] && !r.Permissions["triage"] {
			write = AccessDenied
		}
		if admin, known := r.Permissions["admin"]; known && !admin {
			hook = AccessDenied
		}
	}
	if r.Archived {
		write = AccessDenied
	}
	return write, hook
}
