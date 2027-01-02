import { authStore } from './auth.svelte.js';

const drafts = new Map();
authStore.onBeforeSignOut(() => drafts.clear());

const draftKey = (kind, itemId) => `${authStore.currentUser?.id}:${itemId}:${kind}`;

export const itemDrafts = {
  get: (kind, itemId) => drafts.get(draftKey(kind, itemId)),
  set(kind, itemId, value) {
    if (value == null) drafts.delete(draftKey(kind, itemId));
    else drafts.set(draftKey(kind, itemId), value);
  },
};
