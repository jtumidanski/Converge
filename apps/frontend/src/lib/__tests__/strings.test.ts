import { describe, expect, it } from "vitest";
import { PROVIDER_KIND_LABELS, repositorySearchPlaceholder, strings } from "@/lib/strings";

describe("repositorySearchPlaceholder", () => {
  it("hints at a full URL for forgejo and gitea", () => {
    expect(repositorySearchPlaceholder("forgejo", "https://git.example.test")).toBe(
      "Search repositories, or paste owner/repo or https://git.example.test/owner/repo",
    );
    expect(repositorySearchPlaceholder("gitea", "https://git.example.test")).toBe(
      "Search repositories, or paste owner/repo or https://git.example.test/owner/repo",
    );
  });

  it("falls back to the default for other kinds, or without a base URL", () => {
    expect(repositorySearchPlaceholder("github", "https://api.github.com")).toBe(
      strings.searchRepositoriesPlaceholder,
    );
    expect(repositorySearchPlaceholder(undefined, undefined)).toBe(
      strings.searchRepositoriesPlaceholder,
    );
    expect(repositorySearchPlaceholder("forgejo", undefined)).toBe(
      strings.searchRepositoriesPlaceholder,
    );
  });
});

describe("PROVIDER_KIND_LABELS", () => {
  it("labels every kind", () => {
    expect(PROVIDER_KIND_LABELS).toEqual({
      github: "GitHub",
      gitlab: "GitLab",
      forgejo: "Forgejo",
      gitea: "Gitea",
    });
  });
});
