import { confirm } from '../../composables/useConfirm.js';
import { t } from '../../stores/i18n.svelte.js';
import { matchesShortcut } from '../../utils/keyboardShortcuts.js';

export async function confirmCommentDelete() {
  return confirm({
    title: t('common.delete'),
    message: t('comments.confirmDelete'),
    confirmText: t('common.delete'),
    cancelText: t('common.cancel'),
    variant: 'danger',
  });
}

export function handleEditShortcut(event, shortcut, saveEdit, cancelEdit) {
  if (matchesShortcut(event, shortcut)) {
    event.preventDefault();
    saveEdit();
  } else if (event.key === 'Escape') {
    event.preventDefault();
    cancelEdit();
  }
}

export function isCommentEdited(comment) {
  if (!comment.updated_at || !comment.created_at) return false;
  return new Date(comment.updated_at).getTime() - new Date(comment.created_at).getTime() > 1000;
}
