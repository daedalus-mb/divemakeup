package ui

// AppVersion is the semantic release version displayed in About and diagnostics.
// Release builds can override it via -ldflags "-X github.com/web-casa/divemakeup/internal/ui.AppVersion=...".
var AppVersion = "0.7.12"

const (
	// OfficialWebsiteURL is the canonical Dive Makeup product website.
	OfficialWebsiteURL = "https://dive.makeup"
	// PrivacyPolicyURL is the public Dive Makeup privacy policy required by Apple & Microsoft Store.
	PrivacyPolicyURL = "https://dive.makeup/privacy"
	// SupportURL is the public Dive Makeup support and troubleshooting page.
	SupportURL = "https://dive.makeup/support"
	// GitHubRepoURL is the public Apache-2.0 open-source repository.
	GitHubRepoURL = "https://github.com/web-casa/divemakeup"
)
