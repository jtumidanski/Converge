package forgejo

import "github.com/jtumidanski/converge/internal/provider"

type repoJSON struct {
	Name     string `json:"name"`
	FullName string `json:"full_name"`
	Owner    struct {
		Login string `json:"login"`
	} `json:"owner"`
	DefaultBranch string `json:"default_branch"`
	HTMLURL       string `json:"html_url"`
	CloneURL      string `json:"clone_url"`
}

func (r repoJSON) toModel(providerID string) (provider.Repository, error) {
	return provider.NewRepositoryBuilder().
		SetProviderID(providerID).
		SetFullName(r.FullName).
		SetName(r.Name).
		SetNamespace(r.Owner.Login).
		SetDefaultBranch(r.DefaultBranch).
		SetWebURL(r.HTMLURL).
		SetCloneURL(r.CloneURL).
		Build()
}

type branchJSON struct {
	Name   string `json:"name"`
	Commit struct {
		ID string `json:"id"`
	} `json:"commit"`
}

// toModel derives isDefault from the repository's default branch.
func (b branchJSON) toModel(defaultBranch string) (provider.Branch, error) {
	return provider.NewBranchBuilder().
		SetName(b.Name).
		SetSHA(b.Commit.ID).
		SetDefault(b.Name == defaultBranch).
		Build()
}
