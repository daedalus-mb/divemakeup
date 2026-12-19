//go:build msstore && !mas

package buildflags

const (
	// Channel identifies the Microsoft Store MSIX distribution channel.
	Channel = ChannelMSStore
	// DisableSelfUpdate enforces Microsoft Store Policy 10.2.7 (updates delivered via Microsoft Store only).
	DisableSelfUpdate = true
	// DisableExternalRuntimeDownload enforces Microsoft Store Policy 10.2.7 Strategy A (no online downloading external llama-server.exe).
	DisableExternalRuntimeDownload = true
	// DisableControlledExecution remains false on Microsoft Store (runFullTrust packaged classic Win32 desktop app).
	DisableControlledExecution = false
	// DisableLocalLoopbackProxy remains false on Microsoft Store (loopback bind permitted in packaged classic Win32 app).
	DisableLocalLoopbackProxy = false
	// DisableSelfRelaunch remains false on Microsoft Store (Windows does not use macOS TCC relaunch).
	DisableSelfRelaunch = false
	// StoreListingURL opens the Dive Makeup product listing directly in the Microsoft Store app.
	StoreListingURL = "ms-windows-store://pdp/?productid=9NDRJ6LKX5BK"
)
