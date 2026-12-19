package buildflags

import "testing"

func TestChannelFlagsConsistency(t *testing.T) {
	switch Channel {
	case ChannelDirect:
		if IsStoreBuild() || IsMAS() || IsMSStore() {
			t.Fatalf("direct channel reported store flags: store=%v mas=%v msstore=%v", IsStoreBuild(), IsMAS(), IsMSStore())
		}
		if DisableSelfUpdate || DisableExternalRuntimeDownload || DisableControlledExecution || DisableLocalLoopbackProxy || DisableSelfRelaunch {
			t.Fatal("direct channel must keep all desktop features enabled")
		}
		if StoreListingURL != "" {
			t.Fatalf("direct channel must have empty StoreListingURL, got %q", StoreListingURL)
		}
	case ChannelMAS:
		if !IsStoreBuild() || !IsMAS() || IsMSStore() {
			t.Fatalf("mas channel flags inconsistent: store=%v mas=%v msstore=%v", IsStoreBuild(), IsMAS(), IsMSStore())
		}
		if !DisableSelfUpdate || !DisableExternalRuntimeDownload || !DisableControlledExecution || !DisableLocalLoopbackProxy || !DisableSelfRelaunch {
			t.Fatal("mas channel must disable self-update, external runtime download, controlled execution, loopback proxy, and self-relaunch")
		}
		if StoreListingURL != "" {
			t.Fatalf("mas channel must have empty StoreListingURL, got %q", StoreListingURL)
		}
	case ChannelMSStore:
		if !IsStoreBuild() || IsMAS() || !IsMSStore() {
			t.Fatalf("msstore channel flags inconsistent: store=%v mas=%v msstore=%v", IsStoreBuild(), IsMAS(), IsMSStore())
		}
		if !DisableSelfUpdate || !DisableExternalRuntimeDownload {
			t.Fatal("msstore channel must disable self-update and external runtime binary download (Policy 10.2.7)")
		}
		if DisableControlledExecution || DisableLocalLoopbackProxy || DisableSelfRelaunch {
			t.Fatal("msstore runFullTrust channel should preserve Windows controlled execution and loopback proxy")
		}
		if StoreListingURL != "ms-windows-store://pdp/?productid=9NDRJ6LKX5BK" {
			t.Fatalf("unexpected msstore StoreListingURL: %q", StoreListingURL)
		}
	default:
		t.Fatalf("unexpected Channel value %q", Channel)
	}
}
