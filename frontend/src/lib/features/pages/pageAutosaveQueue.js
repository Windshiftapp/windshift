/** @param {(snapshot: any) => Promise<void>} save */
export function createPageAutosaveQueue(save) {
  let lastSave = Promise.resolve();
  return (snapshot) => {
    const write = () => save(snapshot);
    lastSave = lastSave.then(write, write);
    return lastSave;
  };
}
