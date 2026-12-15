/** Prefix of every sessionStorage key a selection is persisted under. */
export const SELECTION_KEY_PREFIX = "converge:selection:";

/** selectionKey builds the sessionStorage key for one provider/repository. */
export function selectionKey(providerId: string, repository: string): string {
  return `${SELECTION_KEY_PREFIX}${providerId}/${repository}`;
}

export function isSelectionKey(key: string): boolean {
  return key.startsWith(SELECTION_KEY_PREFIX);
}
