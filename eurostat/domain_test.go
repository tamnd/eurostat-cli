package eurostat

import (
	"testing"
)

// These tests are offline: they exercise the URI driver's pure string
// functions and the domain wiring, which need no network. The client's HTTP
// behaviour is covered in eurostat_test.go.

func TestDomainInfo(t *testing.T) {
	info := Domain{}.Info()
	if info.Scheme != "eurostat" {
		t.Errorf("Scheme = %q, want eurostat", info.Scheme)
	}
	if len(info.Hosts) == 0 || info.Hosts[0] != Host {
		t.Errorf("Hosts = %v, want [%s]", info.Hosts, Host)
	}
	if info.Identity.Binary != "eurostat" {
		t.Errorf("Identity.Binary = %q, want eurostat", info.Identity.Binary)
	}
}

func TestClassify(t *testing.T) {
	cases := []struct {
		in  string
		typ string
		id  string
	}{
		{"demo_gind", "dataset", "demo_gind"},
		{"nama_10_gdp", "dataset", "nama_10_gdp"},
		{"https://ec.europa.eu/eurostat/databrowser/view/demo_gind/default/table", "dataset", "demo_gind"},
	}
	for _, tc := range cases {
		typ, id, err := Domain{}.Classify(tc.in)
		if err != nil || typ != tc.typ || id != tc.id {
			t.Errorf("Classify(%q) = (%q, %q, %v), want (%q, %q, nil)",
				tc.in, typ, id, err, tc.typ, tc.id)
		}
	}
}

func TestLocate(t *testing.T) {
	got, err := Domain{}.Locate("dataset", "demo_gind")
	want := "https://ec.europa.eu/eurostat/databrowser/view/demo_gind/default/table"
	if err != nil || got != want {
		t.Errorf("Locate = (%q, %v), want (%q, nil)", got, err, want)
	}
}

func TestLocateUnknownType(t *testing.T) {
	_, err := Domain{}.Locate("unknown", "x")
	if err == nil {
		t.Error("expected error for unknown resource type")
	}
}
