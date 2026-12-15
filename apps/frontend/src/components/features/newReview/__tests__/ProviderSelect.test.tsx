import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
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
  it("shows a human label badge for every provider kind", async () => {
    // Radix Select needs these jsdom gaps filled to open.
    Element.prototype.hasPointerCapture = vi.fn(() => false);
    Element.prototype.setPointerCapture = vi.fn();
    Element.prototype.releasePointerCapture = vi.fn();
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
