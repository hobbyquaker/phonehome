package detect

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/hobbyquaker/phonehome/internal/store"
)

// lists writes invented manufacturers: the numbers belong to the block for documentation or nobody.
func lists(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("Registry,Assignment,Organization Name,Organization Address\n"+body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("oui.csv", `MA-L,00005E,Amazon Technologies Inc.,"P.O Box, Reno"
MA-L,00005D,BSH Hausgeräte GmbH,x
MA-L,00005C,LG Electronics (Mobile Communications),x
MA-L,00005B,"LG  Electronics",x
MA-L,00005A,"Apple, Inc.",x
MA-L,000059,IEEE Registration Authority,x
MA-L,000058,Samsung Electronics,x
MA-L,000057,Ubiquiti Inc,x
MA-L,000056,TP-LINK TECHNOLOGIES CO.,x
MA-L,000055,AVM GmbH,x
`)
	write("mam.csv", "MA-M,0000591,Sonos Inc.,x\n")
	return dir
}

func mac(third string) string { return "00:00:" + third + ":10:00:01" }

func TestDevice(t *testing.T) {
	d, err := New(lists(t), store.KnownKind)
	if err != nil || d.Size() != 11 {
		t.Fatal(err, d.Size())
	}
	for _, c := range []struct{ mac, name, model, kind, by, brand string }{
		{mac("5e"), "", "", "speaker", "vendor", "Amazon"},
		{mac("5e"), "echo-kitchen", "", "speaker", "name", "Amazon"},
		{mac("5e"), "firetv-stick", "", "player", "name", "Amazon"},
		{mac("01"), "steamdeck", "", "console", "name", ""},
		{mac("01"), "PS5-123", "", "console", "name", ""},
		{mac("5e"), "Kindle-Fire", "", "phone", "name", "Amazon"},
		{mac("5d"), "", "", "appliance", "vendor", "Bosch/Siemens"},
		{mac("5b"), "", "", "tv", "vendor", "LG"},
		{mac("5c"), "", "", "phone", "vendor", "LG"},
		{mac("5a"), "Annas-MacBook", "", "computer", "name", "Apple"},
		{"02:00:5e:00:53:01", "Galaxy-Notebook", "", "computer", "name", ""},
		{mac("5a"), "", "", "phone", "vendor", "Apple"},
		{mac("58"), "", "", "", "", "Samsung"},
		{mac("57"), "", "", "network", "vendor", "Ubiquiti"},
		{mac("57"), "uap1", "", "network", "name", "Ubiquiti"},
		{mac("57"), "cam-door", "", "camera", "name", "Ubiquiti"},
		{mac("56"), "", "", "", "", "TP-Link"}, // also cameras and cards for computers
		{mac("55"), "", "", "", "", "AVM"},     // a router may hide people's devices behind it
		{mac("01"), "switch-tool", "", "", "", ""},
		{mac("59"), "", "", "speaker", "vendor", "Sonos"}, // the longer entry
		{"02:00:5e:00:53:01", "", "", "", "", ""},         // made up: says nothing about the manufacturer
		{"02:00:5e:00:53:01", "Annas-iPhone", "", "phone", "name", ""},
		{"02:00:5e:00:53:01", "siemens-oven-1", "", "appliance", "name", ""},
		{mac("01"), "nas", "", "", "", ""},
		{mac("5a"), "bedroom", "AppleTV6,2", "player", "model", "Apple"},
		{mac("5a"), "Annas-iPhone", "AppleTV6,2", "phone", "name", "Apple"}, // a phone cannot be talked into details
		{mac("5a"), "", "MacBook10,1", "computer", "model", "Apple"},
		{mac("01"), "chromecast", "LG SxQ", "speaker", "model", ""},
		{mac("01"), "x", "WiiM Pro Plus Receiver", "player", "model", ""},
		{"nonsense", "", "", "", "", ""},
	} {
		if r := d.Device(c.mac, c.name, store.Said{Model: c.model}); r.Kind != c.kind || r.By != c.by || r.Brand != c.brand {
			t.Errorf("%s %q: %+v", c.mac, c.name, r)
		}
	}
}

func TestWithoutLists(t *testing.T) {
	d, err := New(t.TempDir(), store.KnownKind)
	if err == nil || d == nil {
		t.Fatal("a missing list must be told, and the names must still work")
	}
	if r := d.Device(mac("5e"), "lgtv-living", store.Said{}); r.Kind != "tv" {
		t.Error(r)
	}
	var none *Detector
	if r := none.Device(mac("5e"), "lgtv-living", store.Said{}); r != (Result{}) || none.Size() != 0 {
		t.Error(r)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "oui.csv"), []byte("<html>rejected</html>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := New(dir, store.KnownKind); err == nil {
		t.Error("a page instead of the list was accepted")
	}
}

func TestSaid(t *testing.T) {
	d, err := New(lists(t), store.KnownKind)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		mac, lease string
		said       store.Said
		kind, by   string
	}{
		{mac("01"), "", store.Said{SaidKind: "appliance", SaidName: "Oven"}, "appliance", "service"},
		{mac("5e"), "", store.Said{SaidKind: "thing"}, "speaker", "vendor"},
		{mac("01"), "", store.Said{SaidKind: "thing", Model: "lumi.camera.x1"}, "camera", "model"},
		{mac("01"), "", store.Said{SaidName: "echo-kitchen"}, "", ""}, // a name of its own choice opens nothing
		// Whatever it says, a phone or computer stays one:
		{"02:00:5e:00:53:01", "", store.Said{SaidName: "Annas iPad", SaidKind: "thing", Model: "AppleTV1,1"}, "phone", "name"},
		{mac("01"), "annas-laptop", store.Said{SaidKind: "thing"}, "computer", "name"},
		{mac("5a"), "", store.Said{SaidKind: "thing"}, "phone", "vendor"},
	} {
		if r := d.Device(c.mac, c.lease, c.said); r.Kind != c.kind || r.By != c.by {
			t.Errorf("%+v: %+v", c, r)
		}
	}
}
