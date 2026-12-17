# Frontend Audit — task-006 Forgejo/Gitea provider

- **Scope:** `git diff 182cc9c..26198e6 -- apps/frontend` (18 files: 13 source, 5 test)
- **Guidelines:** frontend-dev-guidelines, with CLAUDE.md deviations (Vitest, thin fetch wrapper, plain service objects)
- **Build/lint/format/tests:** PASS (supplied by caller, not re-run)
- **Overall:** PASS (no Critical or Important findings; 4 minor notes)

## Inventory
- Components: newReview/NewReviewSheet.tsx, ProviderSelect.tsx, RepositorySearch.tsx; settings/UserProviderForm.tsx, UserProviderList.tsx
- Page: pages/ProviderSettingsPage.tsx
- Schema: lib/schemas/userProvider.ts
- Lib: lib/strings.ts, lib/repositoryInput.ts
- Service: services/api/index.ts, services/api/userProviders.ts
- Types: types/models/auth.ts, types/models/provider.ts
- Tests: ProviderSelect, UserProviderForm, repositoryInput, strings, auth schema

## Checklist
| ID | Status | Evidence |
|----|--------|----------|
| FE-01 no `any` | PASS | no `any` in changed non-test files (grep) |
| FE-02 class concat | PASS | no string concatenation of classNames in diff |
| FE-03 no direct client in components | PASS | components import only hooks/strings/types |
| FE-04 no inline Zod in components | PASS | Zod only in lib/schemas/userProvider.ts |
| FE-05 spinners | PASS | UserProviderForm.tsx:189 `animate-spin` is on the submit button only |
| FE-06 hardcoded colors | PASS | only semantic classes added (`text-muted-foreground`) |
| FE-07 mutation | PASS | `Object.entries` map, no push/splice/sort |
| FE-08 default exports | PASS | named exports only |
| FE-09 catch handling | PASS | no new `.catch` in diff |
| FE-10 model shape | PASS (n/a) | `ProviderKind` widened at types/models/provider.ts:1; UserProvider shape unchanged |
| FE-11 service pattern | PASS | userProviders.ts keeps the plain-object pattern (agreed deviation); only import changed |
| FE-12 query keys | PASS (n/a) | no key factories touched |
| FE-13 forms | PASS | still `useForm` + zodResolver in UserProviderForm.tsx |
| FE-14 schema + inferred type | PASS | userProvider.ts:32 and :53 keep `z.infer` types |
| FE-15 cursor-pointer | PASS (n/a) | no new clickable non-button/anchor elements; kind options are `SelectItem` |
| FE-16 tests | PASS | UserProviderForm, ProviderSelect, repositoryInput, strings and auth schema tests were added or extended |
| FE-17 mocks | PASS (n/a) | no `__mocks__` in the service layer, and no service interface changed |

## Minor / non-blocking
1. `UserProviderForm.tsx:261-266` and `:341-346` duplicate the `onKindChange` body, which clears a GitHub default base URL before `setValue("kind")`. Extract it into a shared helper.
2. `UserProviderForm.tsx:157-160` hardcodes the hint "Instance root; /api/v1 is added automatically." and the placeholder `https://git.example.com`. `lib/strings.ts` is the product vocabulary home (the existing form copy is also inline, so this is consistent but not ideal).
3. The `kind === "forgejo" || kind === "gitea"` check is repeated at `UserProviderForm.tsx:106` and `strings.ts` (`repositorySearchPlaceholder`). A shared `isForgejoFamily(kind)` helper would avoid drift.
4. `RepositorySearch` (new `provider` prop and placeholder) and `UserProviderList` (label change) have no dedicated tests. The placeholder logic is covered through `strings.test.ts`, and the labels are covered indirectly. Low risk.

## Blocking
None.
