//go:build !mas && !msstore

package buildflags

const (
	// Channel identifies the active distribution channel.
	Channel = ChannelDirect
	// DisableSelfUpdate disables in-app GitHub Releases update checks and external download links.
	DisableSelfUpdate = false
	// DisableExternalRuntimeDownload disables downloading/extracting external runtime executables (llama-server).
	DisableExternalRuntimeDownload = false
	// DisableControlledExecution disables M1.5 controlled desktop execution and OS AX-only UI paths.
	DisableControlledExecution = false
	// DisableLocalLoopbackProxy disables binding ephemeral 127.0.0.1 TCP listeners inside the process.
	DisableLocalLoopbackProxy = false
	// DisableSelfRelaunch disables invoking App.Relaunch after macOS TCC changes (manual reopen required in App Sandbox).
	DisableSelfRelaunch = false
	// StoreListingURL is the optional store listing deep link for updates on store channels.
	StoreListingURL = ""
)
