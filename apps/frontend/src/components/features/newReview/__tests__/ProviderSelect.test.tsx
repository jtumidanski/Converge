import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { ProviderSelect } from "@/components/features/newReview/ProviderSelect";
import type { Provider, ProviderKind } from "@/types/models/provider";

function provider(id: string, kind: ProviderKind): Provider {
  return {
    id,
    type: "providers",
    attributes: { displayName: `Name ${id}`, kind, baseUrl: "https://example.test" },
  } as Provider;
}

describe("ProviderSelect", () => {
  // Radix Select needs these jsdom gaps filled to open; removed afterwards so
  // the stubs do not leak into other tests in the file's environment.
  const stubbed = ["hasPointerCapture", "setPointerCapture", "releasePointerCapture"] as const;
  beforeEach(() => {
    Element.prototype.hasPointerCapture = vi.fn(() => false);
    Element.prototype.setPointerCapture = vi.fn();
    Element.prototype.releasePointerCapture = vi.fn();
  });
  afterEach(() => {
    for (const name of stubbed) {
      delete (Element.prototype as unknown as Record<string, unknown>)[name];
    }
  });

  it("shows a human label badge for every provider kind", async () => {
    const providers = [
      provider("a", "github"),
      provider("b", "gitlab"),
      provider("c", "forgejo"),
      provider("d", "gitea"),
    ];
    render(<ProviderSelect providers={providers} value={undefined} onChange={() => {}} />);
    await userEvent.click(screen.getByRole("combobox"));
    for (const label of ["GitHub", "GitLab", "Forgejo", "Gitea"]) {
      expect(await screen.findByText(label)).toBeInTheDocument();
    }
  });
});
