import { removeKeys } from "@/lib/storage/store";
import { RECENTS_KEY } from "@/lib/storage/recents";
import { isViewedKey } from "@/lib/storage/viewed";

/**
 * clearAccountData removes the localStorage entries that belong to whoever is
 * signed in: the recent-repositories list (repository names, possibly private)
 * and every review's viewed-file set. localStorage is per browser, not per
 * account, so in hosted mode these must go whenever an account's session ends
 * -- logout, a 401 that forces one, and account deletion -- or the next person
 * to sign in on this browser inherits them.
 *
 * Device preferences that name no account data (theme, change filters) stay.
 */
export function clearAccountData(): void {
  removeKeys((key) => key === RECENTS_KEY || isViewedKey(key));
}
