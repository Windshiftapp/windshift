import { fetchAPI, fetchV2Data } from './core.js';
import { createCrudClient } from './createCrudClient.js';
import { buildQueryString } from './utils.js';

export const notifications = {
  getAll: (params = {}) => {
    return fetchAPI(`/notifications${buildQueryString(params)}`);
  },
  getPage: (params = {}) => {
    return fetchV2Data(`/notifications${buildQueryString(params)}`);
  },
  create: (data) =>
    fetchAPI('/notifications', {
      method: 'POST',
      body: JSON.stringify(data),
    }),
  clearAll: () =>
    fetchAPI('/notifications', {
      method: 'DELETE',
    }),
  dismiss: (id) =>
    fetchAPI(`/notifications/${id}`, {
      method: 'DELETE',
    }),
  markAsRead: (id) =>
    fetchAPI(`/notifications/${id}/read`, {
      method: 'PATCH',
    }),
  markAllAsRead: () =>
    fetchAPI('/notifications/read-all', {
      method: 'PATCH',
    }),
  markAsSeen: (notificationIds) =>
    fetchAPI('/notifications/seen-all', {
      method: 'PATCH',
      body: JSON.stringify({ notification_ids: notificationIds }),
    }),

  markItemAsRead: (itemId) =>
    fetchAPI('/notifications/mark-item-read', {
      method: 'POST',
      body: JSON.stringify({ item_id: itemId }),
    }),
};

export const notificationSettings = {
  ...createCrudClient('/notification-settings'),
  getAvailableEvents: () => fetchAPI('/notification-settings/available-events'),
};
