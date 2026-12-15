import { afterEach, describe, expect, it } from "vitest";
import { clearAccountData } from "@/lib/storage/accountData";
import { RECENTS_KEY } from "@/lib/storage/recents";
import { CHANGE_FILTERS_KEY } from "@/lib/storage/changeFilters";
import { viewedKey } from "@/lib/storage/viewed";
import { selectionKey } from "@/lib/hooks/useSelection";
import { THEME_STORAGE_KEY } from "@/lib/theme/types";

afterEach(() => {
  localStorage.clear();
  sessionStorage.clear();
});

describe("clearAccountData", () => {
  it("removes the recent repositories and every review's viewed set", () => {
    localStorage.setItem(RECENTS_KEY, "[]");
    localStorage.setItem(viewedKey("r1"), "[]");
    localStorage.setItem(viewedKey("r2"), "[]");
    clearAccountData();
    expect(localStorage.getItem(RECENTS_KEY)).toBeNull();
    expect(localStorage.getItem(viewedKey("r1"))).toBeNull();
    expect(localStorage.getItem(viewedKey("r2"))).toBeNull();
  });

  it("keeps device preferences that name no account data", () => {
    localStorage.setItem(THEME_STORAGE_KEY, "dark");
    localStorage.setItem(CHANGE_FILTERS_KEY, '{"hideBots":true,"groupByTicket":false}');
    localStorage.setItem("unrelated.key", "x");
    clearAccountData();
    expect(localStorage.getItem(THEME_STORAGE_KEY)).toBe("dark");
    expect(localStorage.getItem(CHANGE_FILTERS_KEY)).not.toBeNull();
    expect(localStorage.getItem("unrelated.key")).toBe("x");
  });

  it("removes every persisted selection but leaves unrelated sessionStorage", () => {
    sessionStorage.setItem(selectionKey("github", "acme/one"), "[]");
    sessionStorage.setItem(selectionKey("gitlab", "acme/two"), "[]");
    sessionStorage.setItem("unrelated.key", "x");
    clearAccountData();
    expect(sessionStorage.getItem(selectionKey("github", "acme/one"))).toBeNull();
    expect(sessionStorage.getItem(selectionKey("gitlab", "acme/two"))).toBeNull();
    expect(sessionStorage.getItem("unrelated.key")).toBe("x");
  });
});
