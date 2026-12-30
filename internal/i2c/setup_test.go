package i2c

import (
	"runtime"
	"testing"
)

func TestGetSetupStatusSmoke(t *testing.T) {
	mgr := NewManager()
	st := mgr.GetSetupStatus()
	if runtime.GOOS == "linux" && !st.Supported {
		t.Fatalf("expected Supported=true on Linux, got %+v", st)
	}
	if runtime.GOOS != "linux" && st.Supported {
		t.Fatalf("expected Supported=false on %s, got %+v", runtime.GOOS, st)
	}
	t.Logf("supported=%v adapters=%v moduleLoaded=%v devNode=%v anyAccess=%v allAccess=%v needsModprobe=%v needsPerms=%v user=%q group=%q inGroup=%v pkexec=%v nixos=%v etcUdevWritable=%v target=%q",
		st.Supported, st.HasAdapters, st.ModuleLoaded, st.HasAnyDevNode,
		st.AnyAccessible, st.AllAccessible, st.NeedsModprobe, st.NeedsPermissions,
		st.CurrentUser, st.RecommendedGroup, st.UserInGroup, st.HasPkexec,
		st.IsNixOS, st.EtcUdevWritable, st.TargetRulesPath)
}
