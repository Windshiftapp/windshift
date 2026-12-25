import { useEventListener } from 'runed';

export function useSelectionEscape(selection) {
  useEventListener(
    () => window,
    'keydown',
    (event) => {
      const target = event.target;
      const inEditable =
        target instanceof HTMLElement &&
        (target.tagName === 'INPUT' || target.tagName === 'TEXTAREA' || target.isContentEditable);
      if (event.key === 'Escape' && selection.selectionMode && !inEditable) {
        event.preventDefault();
        selection.exitSelectionMode();
      }
    }
  );
}
