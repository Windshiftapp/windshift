import { fetchV2Data } from './core.js';

const base = (workspaceId) => `/workspaces/${workspaceId}/alert-rules`;

export const workspaceAlerts = {
  list: (workspaceId) => fetchV2Data(base(workspaceId)),
  create: (workspaceId, data) =>
    fetchV2Data(base(workspaceId), {
      method: 'POST',
      body: JSON.stringify(data),
    }),
  update: (workspaceId, ruleId, data) =>
    fetchV2Data(`${base(workspaceId)}/${ruleId}`, {
      method: 'PUT',
      body: JSON.stringify(data),
    }),
  remove: (workspaceId, ruleId) =>
    fetchV2Data(`${base(workspaceId)}/${ruleId}`, { method: 'DELETE' }),
  listMine: () => fetchV2Data('/users/me/workspace-alerts'),
  setMuted: (workspaceId, muted) =>
    fetchV2Data(`/users/me/workspace-alerts/${workspaceId}`, {
      method: 'PUT',
      body: JSON.stringify({ muted }),
    }),
};
