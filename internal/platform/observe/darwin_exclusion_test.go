package observe

import "testing"

func TestCanUseDarwinAppExclusion(t *testing.T) {
	tests := []struct {
		name             string
		excludePIDs      []int
		excludeWindowIDs []uint64
		excludedAppPIDs  map[int]struct{}
		ownVisiblePIDs   []int
		alivePIDs        map[int]bool
		want             bool
	}{
		{
			name:            "all_live_exclude_pids_and_visible_windows_covered",
			excludePIDs:     []int{100, 200},
			excludedAppPIDs: map[int]struct{}{100: {}, 200: {}},
			ownVisiblePIDs:  []int{100},
			alivePIDs:       map[int]bool{100: true, 200: true},
			want:            true,
		},
		{
			name:            "live_headless_helper_pid_missing_with_zero_visible_windows_keeps_app_exclusion",
			excludePIDs:     []int{100, 200},
			excludedAppPIDs: map[int]struct{}{100: {}},
			ownVisiblePIDs:  []int{100},
			alivePIDs:       map[int]bool{100: true, 200: true},
			want:            true,
		},
		{
			name:            "dead_helper_pid_missing_is_ignored",
			excludePIDs:     []int{100, 999},
			excludedAppPIDs: map[int]struct{}{100: {}},
			ownVisiblePIDs:  []int{100},
			alivePIDs:       map[int]bool{100: true, 999: false},
			want:            true,
		},
		{
			name:             "non_empty_exclude_window_ids_disables_app_exclusion",
			excludePIDs:      []int{100},
			excludeWindowIDs: []uint64{42},
			excludedAppPIDs:  map[int]struct{}{100: {}},
			ownVisiblePIDs:   []int{100},
			alivePIDs:        map[int]bool{100: true},
			want:             false,
		},
		{
			name:            "own_visible_window_pid_not_excluded",
			excludePIDs:     []int{100},
			excludedAppPIDs: map[int]struct{}{100: {}},
			ownVisiblePIDs:  []int{100, 300},
			alivePIDs:       map[int]bool{100: true},
			want:            false,
		},
		{
			name:            "empty_excluded_apps",
			excludePIDs:     []int{100},
			excludedAppPIDs: map[int]struct{}{},
			ownVisiblePIDs:  nil,
			alivePIDs:       map[int]bool{100: true},
			want:            false,
		},
		{
			name:            "non_positive_exclude_pid_ignored",
			excludePIDs:     []int{0, -1, 100},
			excludedAppPIDs: map[int]struct{}{100: {}},
			ownVisiblePIDs:  nil,
			alivePIDs:       map[int]bool{100: true},
			want:            true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := canUseDarwinAppExclusion(
				tc.excludePIDs,
				tc.excludeWindowIDs,
				tc.excludedAppPIDs,
				tc.ownVisiblePIDs,
				func(pid int) bool { return tc.alivePIDs[pid] },
			)
			if got != tc.want {
				t.Fatalf("canUseDarwinAppExclusion() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCanUseDarwinAppExclusionNilAliveCheckFailsClosed(t *testing.T) {
	got := canUseDarwinAppExclusion(
		[]int{100, 200},
		nil,
		map[int]struct{}{100: {}},
		[]int{100},
		nil,
	)
	if got {
		t.Fatal("expected nil isPIDAlive with missing excludePID to fail closed (false)")
	}
}
