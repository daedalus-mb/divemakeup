// Package buildflags defines compile-time distribution channel capabilities for Dive Makeup.
//
// Distribution channels are selected via Go build tags:
//   - default (!mas && !msstore): direct distribution (notarized macOS DMG, Windows Portable/MSIX, Linux).
//   - -tags=mas: Mac App Store single-process sandboxed M1 Read-Only Tutor build (paired with -tags=mygo_appstore,mas).
//   - -tags=msstore: Microsoft Store MSIX build compliant with Store Policy 10.2.7 (Strategy A).
//
// This package is strictly zero-MyGo and pure-Go (zero external or OS FFI imports).
package buildflags

const (
	// ChannelDirect identifies direct website / GitHub Releases distribution.
	ChannelDirect = "direct"
	// ChannelMAS identifies Mac App Store sandboxed distribution.
	ChannelMAS = "mas"
	// ChannelMSStore identifies Microsoft Store MSIX distribution.
	ChannelMSStore = "msstore"
)

// IsStoreBuild reports whether this binary was compiled for an official app store channel (MAS or Microsoft Store).
func IsStoreBuild() bool {
	return Channel == ChannelMAS || Channel == ChannelMSStore
}

// IsMAS reports whether this binary was compiled for the Mac App Store.
func IsMAS() bool {
	return Channel == ChannelMAS
}

// IsMSStore reports whether this binary was compiled for the Microsoft Store.
func IsMSStore() bool {
	return Channel == ChannelMSStore
}
