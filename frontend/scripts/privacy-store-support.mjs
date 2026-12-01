export function memoryFacade(store, onWrite = () => {}) {
  const keys = new Set();
  const write = store.setItem.bind(store);
  const remove = store.removeItem.bind(store);
  store.setItem = (key, value) => { keys.add(key); onWrite(key); write(key, String(value)); };
  store.removeItem = (key) => { keys.delete(key); remove(key); };
  return {
    get: (key) => store.getItem(key) ?? undefined,
    set: (key, value) => { store.setItem(key, value); },
    delete: (key) => { store.removeItem(key); },
    clear: () => { for (const key of [...keys]) store.removeItem(key); },
  };
}
