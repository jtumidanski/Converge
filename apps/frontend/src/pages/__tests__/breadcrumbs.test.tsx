import { afterAll, beforeAll, describe, expect, it, vi } from "vitest";
import { server } from "@/test/server";
import { renderWithProviders } from "@/test/render";
import { useBreadcrumbs } from "@/lib/breadcrumbs/useBreadcrumbs";
import { LoginPage } from "@/pages/LoginPage";
import { RegisterPage } from "@/pages/RegisterPage";
import { ProviderSettingsPage } from "@/pages/ProviderSettingsPage";
import { AccountSettingsPage } from "@/pages/AccountSettingsPage";

// Spy on the real hook (calling through) so the test asserts each page
// published its trail, independent of AppShell's default rendering.
vi.mock("@/lib/breadcrumbs/useBreadcrumbs", async (importOriginal) => {
  const actual = await importOriginal<typeof import("@/lib/breadcrumbs/useBreadcrumbs")>();
  return { ...actual, useBreadcrumbs: vi.fn(actual.useBreadcrumbs) };
});

beforeAll(() => server.listen({ onUnhandledFrame: "bypass" }));
afterAll(() => server.close());

describe("hosted page breadcrumbs", () => {
  it("LoginPage publishes Log in", () => {
    renderWithProviders(<LoginPage />);
    expect(useBreadcrumbs).toHaveBeenCalledWith([{ label: "Log in" }]);
  });

  it("RegisterPage publishes Register", () => {
    renderWithProviders(<RegisterPage />);
    expect(useBreadcrumbs).toHaveBeenCalledWith([{ label: "Register" }]);
  });

  it("ProviderSettingsPage publishes Settings > Providers", () => {
    renderWithProviders(<ProviderSettingsPage />);
    expect(useBreadcrumbs).toHaveBeenCalledWith([{ label: "Settings" }, { label: "Providers" }]);
  });

  it("AccountSettingsPage publishes Settings > Account", () => {
    renderWithProviders(<AccountSettingsPage />);
    expect(useBreadcrumbs).toHaveBeenCalledWith([{ label: "Settings" }, { label: "Account" }]);
  });
});
