package firmware

import "testing"

func TestCompareOpenWRTVersion(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"24.10.0-rc2", "24.10.0", -1},
		{"24.10.0", "24.10.1", -1},
		{"24.10.5", "25.12.0", -1},
		{"25.12.6", "25.12.6", 0},
		{"25.12.7", "25.12.6", 1},
		{"25.12.6", "24.10.9", 1},
	}
	for _, tc := range cases {
		if got := CompareOpenWRTVersion(tc.a, tc.b); got != tc.want {
			t.Errorf("CompareOpenWRTVersion(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestEvaluateNodeFirmware(t *testing.T) {
	ov := &openWRTOverview{
		Latest: []string{"25.12.7", "24.10.5"},
		Branches: map[string]openWRTBranch{
			"25.12": {Name: "25.12", Enabled: true, Versions: []string{"25.12.7", "25.12.6"}},
			"24.10": {Name: "24.10", Enabled: true, Versions: []string{"24.10.5", "24.10.4"}},
		},
	}

	st := EvaluateNodeFirmware("n1", "Router", "Linksys MX4300", "qualcommax/ipq807x", "25.12.6", ov)
	if !st.UpdateAvailable || st.Status != "update_available" || st.LatestVersion != "25.12.7" || !st.BranchUpdateAvailable {
		t.Fatalf("expected update_available to 25.12.7, got %+v", st)
	}
	if st.DownloadURL == "" {
		t.Errorf("expected non-empty Firmware Selector download URL")
	}

	up := EvaluateNodeFirmware("n2", "AP", "Linksys MX4300", "qualcommax/ipq807x", "25.12.7", ov)
	if up.UpdateAvailable || up.Status != "up_to_date" {
		t.Fatalf("expected up_to_date, got %+v", up)
	}

	snap := EvaluateNodeFirmware("n3", "Lab", "x86", "x86/64", "SNAPSHOT", ov)
	if snap.UpdateAvailable || snap.Status != "snapshot" {
		t.Fatalf("expected snapshot without update alert, got %+v", snap)
	}
}
