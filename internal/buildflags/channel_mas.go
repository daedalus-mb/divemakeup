//go:build mas && !msstore

package buildflags

const (
	// Channel identifies the Mac App Store distribution channel.
	Channel = ChannelMAS
	// DisableSelfUpdate enforces Apple App Review Guideline 2.4.5(vii) (updates via Mac App Store only).
	DisableSelfUpdate = true
	// DisableExternalRuntimeDownload enforces Apple Guideline 2.4.5(iv) & 2.5.2 (no downloading/running external executables).
	DisableExternalRuntimeDownload = true
	// DisableControlledExecution enforces Apple Guideline 2.4.5(i) & App Sandbox (M1 Read-Only Tutor only).
	DisableControlledExecution = true
	// DisableLocalLoopbackProxy avoids net.Listen("tcp", "127.0.0.1:0") EPERM under minimal App Sandbox (no network.server).
	DisableLocalLoopbackProxy = true
	// DisableSelfRelaunch replaces unreliable /usr/bin/open -n self-relaunch inside macOS App Sandbox with manual reopen guidance.
	DisableSelfRelaunch = true
	// StoreListingURL is empty on MAS (updates are managed directly through the Mac App Store app).
	StoreListingURL = ""
)
