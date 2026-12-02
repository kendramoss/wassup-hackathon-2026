// A small in-memory cache for page data that is slow to load and rarely
// changes, such as the Examples list and its cards (#1189). It lives as long
// as the tab: going back to a page shows what it showed before at once, and
// the page refreshes it quietly in the background. A full reload starts
// empty. Only answers are kept; a failed load is never cached.

type Entry = { value?: unknown; has: boolean; pending?: Promise<unknown> };

const store = new Map<string, Entry>();

/** The last answer for key, if there is one. */
export function peek<T>(key: string): T | undefined {
  const e = store.get(key);
  return e?.has ? (e.value as T) : undefined;
}

/** Whether key has an answer. */
export function has(key: string): boolean {
  return store.get(key)?.has ?? false;
}

/** Keep value as the answer for key. */
export function put<T>(key: string, value: T): T {
  store.set(key, { value, has: true });
  return value;
}

/**
 * Load key: one request at a time per key (two cards asking for the same
 * case share it), and the answer is kept. A failure is passed on and not
 * kept, so the last good answer stays.
 */
export function load<T>(key: string, fetcher: () => Promise<T>): Promise<T> {
  const e = store.get(key);
  if (e?.pending) return e.pending as Promise<T>;
  const pending = fetcher().then(
    (value) => {
      store.set(key, { value, has: true });
      return value;
    },
    (err) => {
      const now = store.get(key);
      if (now) store.set(key, { value: now.value, has: now.has });
      throw err;
    },
  );
  store.set(key, { value: e?.value, has: e?.has ?? false, pending });
  return pending;
}

/** Forget every key that starts with prefix (or all, with no prefix). */
export function forget(prefix = ""): void {
  for (const k of [...store.keys()]) if (k.startsWith(prefix)) store.delete(k);
}
