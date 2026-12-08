const NON_TEXT_INPUT_TYPES = new Set([
  'button',
  'checkbox',
  'color',
  'file',
  'image',
  'radio',
  'range',
  'reset',
  'submit',
]);

export function isTextEntryEvent(event) {
  const target =
    event.target instanceof Element
      ? event.target.closest('input, textarea, select, [contenteditable]')
      : null;
  if (!target) return false;
  if (target instanceof HTMLInputElement) return !NON_TEXT_INPUT_TYPES.has(target.type);
  if (target instanceof HTMLElement && target.hasAttribute('contenteditable')) {
    return target.isContentEditable;
  }
  return true;
}

export function preventRangeTextSelection(event) {
  if (event.shiftKey && event.button === 0 && !isTextEntryEvent(event)) event.preventDefault();
}
