import { Plugin, PluginKey } from '@milkdown/kit/prose/state';
import { Decoration, DecorationSet } from '@milkdown/kit/prose/view';
import { $prose } from '@milkdown/kit/utils';

const CALLOUT_MARKER = /^\[!([a-z]+)\]\s*$/i;

const CALLOUT_VARIANTS = new Map([
  ['info', 'info'],
  ['note', 'note'],
  ['important', 'note'],
  ['success', 'success'],
  ['tip', 'success'],
  ['warning', 'warning'],
  ['error', 'error'],
  ['caution', 'error'],
  ['custom', 'neutral'],
]);

const calloutPluginKey = new PluginKey('callout');

function buildDecorations(doc) {
  const decorations = [];
  doc.descendants((node, pos) => {
    if (node.type.name !== 'blockquote') return;
    const paragraph = node.firstChild;
    const marker = paragraph?.firstChild;
    const type = marker?.isText ? CALLOUT_MARKER.exec(marker.text)?.[1].toLowerCase() : undefined;
    const variant = CALLOUT_VARIANTS.get(type);
    if (!variant) return;

    decorations.push(
      Decoration.node(pos, pos + node.nodeSize, {
        class: `callout callout-${variant}`,
        'data-testid': `milkdown-callout-${variant}`,
      })
    );

    const paragraphStart = pos + 1;
    if (paragraph.childCount === 1) {
      decorations.push(
        Decoration.node(paragraphStart, paragraphStart + paragraph.nodeSize, {
          class: 'callout-marker',
        })
      );
      return;
    }

    const markerStart = paragraphStart + 1;
    const markerEnd = markerStart + marker.nodeSize;
    decorations.push(Decoration.inline(markerStart, markerEnd, { class: 'callout-marker' }));
    if (paragraph.child(1).type.name === 'hardbreak') {
      decorations.push(
        Decoration.inline(markerEnd, markerEnd + 1, { class: 'callout-marker-break' })
      );
    }
  });
  return DecorationSet.create(doc, decorations);
}

export const calloutPlugin = $prose(
  () =>
    new Plugin({
      key: calloutPluginKey,
      state: {
        init: (_, { doc }) => buildDecorations(doc),
        apply: (tr, value) => (tr.docChanged ? buildDecorations(tr.doc) : value),
      },
      props: {
        decorations(state) {
          return this.getState(state);
        },
      },
    })
);
