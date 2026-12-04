package geoip

import (
	"bytes"
	"testing"
)

func TestManagerEmptyStatusAndInvalidUpload(t *testing.T) {
	mgr := Open(t.TempDir())
	st := mgr.Status()
	if st.CityLoaded || st.ASNLoaded {
		t.Fatalf("expected empty status on fresh dir, got %+v", st)
	}
	if res := mgr.Lookup("198.51.100.44"); res.HasCoords || res.CountryCode != "" || res.ASN != 0 {
		t.Fatalf("expected empty lookup without loaded mmdb, got %+v", res)
	}

	if _, err := mgr.Upload("bad.mmdb", bytes.NewReader([]byte("not-a-valid-mmdb"))); err == nil {
		t.Fatalf("expected error uploading invalid .mmdb file")
	}
}
