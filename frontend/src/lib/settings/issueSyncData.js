import { issueSync, workspaceSCM } from '../api/scm.js';

function supportsIssueSyncCredentials(authStatus) {
  if (!authStatus) return false;
  switch (authStatus.auth_method) {
    case 'oauth':
      return authStatus.has_workspace_token === true;
    case 'pat':
      return authStatus.has_workspace_pat === true || authStatus.has_provider_pat === true;
    case 'github_app':
      return authStatus.has_github_app_key === true;
    default:
      return authStatus.is_authenticated === true;
  }
}

export async function loadIssueSyncLinkedRepositories(workspaceId) {
  const connections = await workspaceSCM.getConnectionsOverview(workspaceId, {
    includeRepositories: true,
    includeAuthStatus: true,
  });
  return (Array.isArray(connections) ? connections : []).flatMap((connection) => {
    if (connection?.enabled === false || !Array.isArray(connection?.repositories)) return [];
    const credentialsConfigured = supportsIssueSyncCredentials(connection.auth_status);
    return connection.repositories
      .filter((repository) => repository.is_active !== false)
      .map((repository) => ({
        ...repository,
        provider_type: connection.provider_type,
        credentials_configured: credentialsConfigured,
      }));
  });
}

/** Load Issue Sync setup data concurrently while reusing workspace references. */
export async function loadIssueSyncPageData(referenceStore, workspaceId) {
  const configRequest = issueSync.getConfig(workspaceId).catch((error) => {
    if (error?.status === 404) return null;
    throw error;
  });
  const [config, linkedRepositories] = await Promise.all([
    configRequest,
    loadIssueSyncLinkedRepositories(workspaceId),
    referenceStore.initialize(workspaceId),
  ]);
  return {
    config,
    linkedRepositories,
    itemTypes: Array.isArray(referenceStore.itemTypes) ? referenceStore.itemTypes : [],
    priorities: Array.isArray(referenceStore.priorities) ? referenceStore.priorities : [],
    users: Array.isArray(referenceStore.users) ? referenceStore.users : [],
    milestones: Array.isArray(referenceStore.milestones) ? referenceStore.milestones : [],
    labels: Array.isArray(referenceStore.labels) ? referenceStore.labels : [],
  };
}
