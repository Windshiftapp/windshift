import { fetchV2Data } from './core.js';

// Incident state is attached to a work item, so the lifecycle is item-scoped.
export const itemIncidents = {
  get: (itemId) => fetchV2Data(`/items/${itemId}/incident`),
  listHistory: (itemId) => fetchV2Data(`/items/${itemId}/incidents`),
  list: (params = {}) => {
    const query = new URLSearchParams();
    if (params.status) query.set('status', params.status);
    if (params.policy_id) query.set('policy_id', String(params.policy_id));
    const suffix = query.toString() ? `?${query.toString()}` : '';
    return fetchV2Data(`/incidents${suffix}`);
  },
  trigger: (itemId, data = {}) =>
    fetchV2Data(`/items/${itemId}/incident`, {
      method: 'POST',
      body: JSON.stringify(data),
    }),
  acknowledge: (itemId) =>
    fetchV2Data(`/items/${itemId}/incident/acknowledge`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  unacknowledge: (itemId) =>
    fetchV2Data(`/items/${itemId}/incident/unacknowledge`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  resolve: (itemId) =>
    fetchV2Data(`/items/${itemId}/incident/resolve`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  snooze: (itemId, until) =>
    fetchV2Data(`/items/${itemId}/incident/snooze`, {
      method: 'POST',
      body: JSON.stringify({ until }),
    }),
};
