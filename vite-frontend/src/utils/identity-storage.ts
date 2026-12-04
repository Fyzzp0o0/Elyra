// Plain storage helpers: single Elyra-named key, no legacy migration.

export function getStoredValue(storage: Storage, key: string): string | null {
  return storage.getItem(key);
}

export function setStoredValue(storage: Storage, key: string, value: string) {
  storage.setItem(key, value);
}

export function removeStoredValue(storage: Storage, key: string) {
  storage.removeItem(key);
}
