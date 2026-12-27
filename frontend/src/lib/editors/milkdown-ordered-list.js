import { orderedListAttr, orderedListSchema } from '@milkdown/kit/preset/commonmark';

export const orderedListStart = orderedListSchema.extendSchema((prev) => (ctx) => {
  const base = prev(ctx);
  return {
    ...base,
    toDOM: (node) => [
      'ol',
      {
        ...ctx.get(orderedListAttr.key)(node),
        start: node.attrs.order,
        'data-spread': node.attrs.spread,
      },
      0,
    ],
    parseMarkdown: {
      ...base.parseMarkdown,
      runner: (state, node, type) => {
        state
          .openNode(type, { spread: `${node.spread ?? true}`, order: node.start ?? 1 })
          .next(node.children)
          .closeNode();
      },
    },
    toMarkdown: {
      ...base.toMarkdown,
      runner: (state, node) => {
        state
          .openNode('list', undefined, {
            ordered: true,
            start: node.attrs.order,
            spread: node.attrs.spread === 'true',
          })
          .next(node.content)
          .closeNode();
      },
    },
  };
});
