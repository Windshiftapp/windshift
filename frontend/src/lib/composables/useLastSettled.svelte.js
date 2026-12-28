/**
 * Keeps the last settled value on screen while its source is cleared and read
 * again. Follows the source until a first value has settled, and drops the
 * value once the source settles without one. A source that changes its scope
 * keeps the previous scope's value until the new one has settled. For display
 * only: decisions and writes read the source.
 *
 * @template T
 * @param {() => T} getValue
 * @param {() => boolean} isSettled Whether the source currently holds a final value.
 * @returns {{ readonly current: T }}
 */
export function useLastSettled(getValue, isSettled) {
  /** @type {{ value: T }|null} */
  let settled = null;
  const current = $derived.by(() => {
    const value = getValue();
    if (isSettled()) settled = { value };
    return settled ? settled.value : value;
  });

  return {
    get current() {
      return current;
    },
  };
}
