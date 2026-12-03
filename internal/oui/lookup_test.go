package oui

import (
	"strings"
	"testing"
)

func TestOfflineOUILookupAndPrefixPrecedence(t *testing.T) {
	db, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("oui.Open: %v", err)
	}
	if st := db.Status(); st.Source != "bundled" || st.EntryCount < 50 {
		t.Fatalf("unexpected baseline status: %+v", st)
	}

	// 24-bit MA-L lookup (Raspberry Pi)
	v, rand := db.Lookup("dc:a6:32:11:22:33")
	if !strings.Contains(v, "Raspberry Pi") || rand {
		t.Errorf("24-bit lookup = (%q, %v), want Raspberry Pi, false", v, rand)
	}

	// 36-bit MA-S lookup takes precedence over 24-bit
	v36, _ := db.Lookup("70:b3:d5:10:00:aa")
	if !strings.Contains(v36, "MA-S IoT Sensor") {
		t.Errorf("36-bit MA-S lookup = %q, want MA-S IoT Sensor", v36)
	}

	// 28-bit MA-M lookup
	v28, _ := db.Lookup("00:55:da:10:aa:bb")
	if !strings.Contains(v28, "MA-M Mid-Block") {
		t.Errorf("28-bit MA-M lookup = %q, want MA-M Mid-Block", v28)
	}

	// Locally-administered / randomized unicast MAC (bit 1 of first octet set, bit 0 clear)
	_, isRand := db.Lookup("da:a1:19:00:11:22")
	if !isRand {
		t.Error("expected da:a1:19:00:11:22 to be detected as randomized MAC")
	}

	// Hot-reload custom IEEE CSV upload
	csvData := `Registry,Assignment,Organization Name,Organization Address
MA-L,001122,Acme Network Labs,123 Test St
MA-L,001123,Beta IoT Corp,456 Test St
MA-L,001124,Gamma Systems,789 Test St
MA-L,001125,Delta Devices,101 Test St
MA-L,001126,Epsilon Tech,202 Test St
MA-L,001127,Zeta Gear,303 Test St
MA-L,001128,Eta Home,404 Test St
MA-L,001129,Theta Sensors,505 Test St
MA-L,00112A,Iota Compute,606 Test St
MA-M,0022334,Kappa MidBlock,707 Test St
MA-S,003344556,Lambda MicroBlock,808 Test St
`
	st, err := db.Upload(strings.NewReader(csvData))
	if err != nil {
		t.Fatalf("Upload IEEE CSV: %v", err)
	}
	if st.Source != "custom" || st.EntryCount != 11 {
		t.Fatalf("unexpected custom status: %+v", st)
	}
	if vCustom, _ := db.Lookup("00:11:22:aa:bb:cc"); vCustom != "Acme Network Labs" {
		t.Errorf("custom 24-bit lookup = %q, want Acme Network Labs", vCustom)
	}
	if vCustom36, _ := db.Lookup("00:33:44:55:60:ff"); vCustom36 != "Lambda MicroBlock" {
		t.Errorf("custom 36-bit lookup = %q, want Lambda MicroBlock", vCustom36)
	}
}
