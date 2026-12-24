import { toLogical } from '../runtime/contextPath.js';

/**
 * Returns the attachment behind a clicked image in rendered markdown, ready for
 * the attachment lightbox. Links and controls keep their own click, and images
 * that are not attachments are ignored: both return null.
 *
 * @param {MouseEvent} event
 * @returns {{ id: number, original_filename: string, mime_type: string } | null}
 */
export function clickedAttachmentImage(event) {
  const target = /** @type {Element | null} */ (event.target);
  if (target?.closest('a[href], button, input, textarea, select')) return null;
  const image = target?.closest('img');
  const src = toLogical(image?.getAttribute('src'));
  const id = Number(src?.match(/^\/api\/(?:v2\/)?attachments\/(\d+)\//)?.[1]);
  if (!id) return null;
  return { id, original_filename: image?.alt || 'image', mime_type: 'image/*' };
}
