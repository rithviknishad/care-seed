package setup

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestTemplatesLoad(t *testing.T) {
	ts := Templates()
	if len(ts) != 2 || ts[0].ID != "clinic" || ts[1].ID != "pharmacy" {
		t.Fatalf("templates: %v", ts)
	}
	for _, tp := range ts {
		if len(tp.Medicines()) != 30 {
			t.Errorf("%s: %d medicines", tp.ID, len(tp.Medicines()))
		}
	}
	if got := Get("clinic").Forms(); len(got) != 4 {
		t.Errorf("clinic forms: %v", got)
	}
	if Get("pharmacy").Medicines()[0].Price == "" || Get("clinic").Medicines()[0].Price != "" {
		t.Error("only the pharmacy has prices")
	}
}

func TestPhone(t *testing.T) {
	for in, want := range map[string]string{
		"98765 43210":     "+919876543210",
		"+91 98765 43210": "+919876543210",
		"919876543210":    "+919876543210",
		"0484 2345678":    "+914842345678",
		"":                "",
	} {
		if got := Phone(in); got != want {
			t.Errorf("Phone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	a := Account{FirstName: "Asha", LastName: "Varma", Username: "ashavarma"}
	for pw, bad := range map[string]bool{
		"":               true,
		"short1":         true,
		"1234567890":     true,
		"password123":    true,
		"ashavarma1":     true, // like the name
		"lotus-kite-42":  false,
		"Monsoon rains!": false,
	} {
		if got := CheckPassword(pw, a) != ""; got != bad {
			t.Errorf("CheckPassword(%q) refused=%v, want %v (%s)", pw, got, bad, CheckPassword(pw, a))
		}
	}
}

func TestCheckAnswers(t *testing.T) {
	a := Answers{Template: "clinic", Language: "en"}
	a.Facility = FacilityAnswers{Name: "Sunrise Clinic", Phone: "9000001234", State: "kerala", District: "ernakulam", Pincode: "682001"}
	a.Account = Account{FirstName: "Asha", LastName: "Varma", Username: "Asha", Phone: "9000000001"}
	a.Normalize()
	if e := a.Check(true); len(e) != 0 {
		t.Fatalf("unexpected problems: %v", e)
	}
	if a.Facility.State != "Kerala" || a.Facility.District != "Ernakulam" || a.Account.Username != "asha" {
		t.Errorf("not normalized: %+v", a)
	}
	b := Answers{Facility: FacilityAnswers{Pincode: "12345"}}
	e := b.Check(false)
	if len(e) != 1 || !strings.Contains(e["facility.pincode"], "6-digit") {
		t.Errorf("partial check: %v", e)
	}
	if e := (Answers{}).Check(true); len(e) < 8 {
		t.Errorf("complete check of nothing: %v", e)
	}
}

// SEED_DUMP=clinic go test ./internal/setup -run TestDump writes a script input for trying the
// setup script by hand in a test box.
func TestDump(t *testing.T) {
	id := os.Getenv("SEED_DUMP")
	if id == "" {
		t.Skip("SEED_DUMP not set")
	}
	a := Answers{Template: id, Language: "en"}
	a.Facility = FacilityAnswers{Name: "Sunrise " + Get(id).Label, Phone: "9000001234", State: "Kerala", District: "Ernakulam", Pincode: "682001", Address: "12 Temple Road"}
	a.Account = Account{FirstName: "Asha", LastName: "Varma", Username: "asha", Phone: "9000000001"}
	a.Normalize()
	in := Input{Mode: os.Getenv("SEED_MODE"), Template: Get(id), Answers: &a, Password: "lotus-kite-42"}
	if in.Mode == "" {
		in.Mode = "apply"
	}
	b, _ := json.Marshal(in)
	os.WriteFile(os.Getenv("SEED_OUT"), b, 0o644)
}

// The Setup Assistant reads these lists' lengths: a template without forms or beds gives empty
// lists, never null.
func TestSummaryListsAreNotNull(t *testing.T) {
	p := Get("pharmacy")
	rooms, beds := p.LocationNames()
	for name, v := range map[string]any{"forms": p.Forms(), "rooms": rooms, "beds": beds, "medicines": p.Medicines()} {
		if b, _ := json.Marshal(v); string(b) == "null" {
			t.Errorf("%s is null", name)
		}
	}
}
