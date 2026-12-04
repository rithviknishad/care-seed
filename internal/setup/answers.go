package setup

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net/mail"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/rithviknishad/care-seed/internal/files"
	"github.com/rithviknishad/care-seed/internal/paths"
)

// Answers are what Hello asks, without the password (which stays in memory only).
type Answers struct {
	Language     string          `json:"language"`
	Template     string          `json:"template"`
	Facility     FacilityAnswers `json:"facility"`
	Account      Account         `json:"account"`
	ErrorReports *bool           `json:"error_reports,omitempty"`
}

type FacilityAnswers struct {
	Name     string `json:"name"`
	Phone    string `json:"phone"`
	State    string `json:"state"`
	District string `json:"district"`
	Pincode  string `json:"pincode"`
	Address  string `json:"address"`
}

type Account struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
	Phone     string `json:"phone"`
	Email     string `json:"email"`
	Gender    string `json:"gender"`
}

// Languages are Care's (care_fe src/i18n.ts).
var Languages = []string{"en", "hi", "ta", "ml", "mr", "kn"}

// Genders are Care's user genders; "" is "prefer not to say".
var Genders = []string{"female", "male", "transgender", "non_binary"}

// LoadAnswers reads the saved answers; none gives empty answers.
func LoadAnswers() (Answers, error) {
	var a Answers
	b, err := os.ReadFile(paths.P(paths.Answers))
	if errors.Is(err, os.ErrNotExist) {
		return a, nil
	}
	if err != nil {
		return a, err
	}
	return a, json.Unmarshal(b, &a)
}

// Save writes the answers (0600: they hold the operator's phone number).
func (a Answers) Save() error {
	b, err := json.MarshalIndent(a, "", "  ")
	if err != nil {
		return err
	}
	_, err = files.Write(paths.P(paths.Answers), append(b, '\n'), 0o600)
	return err
}

// RemoveAnswers deletes the saved answers once Care holds them.
func RemoveAnswers() { os.Remove(paths.P(paths.Answers)) }

// Normalize trims the answers and puts phone numbers in Care's form (+91…).
func (a *Answers) Normalize() {
	trim := func(s ...*string) {
		for _, p := range s {
			*p = strings.Join(strings.Fields(*p), " ")
		}
	}
	f, ac := &a.Facility, &a.Account
	trim(&f.Name, &f.State, &f.District, &f.Pincode, &ac.FirstName, &ac.LastName, &ac.Email)
	f.Address = strings.TrimSpace(f.Address)
	ac.Username = strings.ToLower(strings.TrimSpace(ac.Username))
	f.Phone = Phone(f.Phone)
	ac.Phone = Phone(ac.Phone)
	if r := Region(); r.has(f.State) {
		f.State = r.canonState(f.State)
		if d := r.canonDistrict(f.State, f.District); d != "" {
			f.District = d
		}
	}
}

// Phone puts an Indian number in Care's form: "98765 43210" and "0484 2345678" become
// "+919876543210" and "+914842345678". Anything else is returned trimmed, for the check to refuse.
func Phone(s string) string {
	d := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, s)
	switch {
	case d == "":
		return ""
	case strings.HasPrefix(strings.TrimSpace(s), "+") && strings.HasPrefix(d, "91"):
		return "+" + d
	case len(d) == 12 && strings.HasPrefix(d, "91"):
		return "+" + d
	case strings.HasPrefix(d, "0"):
		return "+91" + strings.TrimLeft(d, "0")
	default:
		return "+91" + d
	}
}

// Care's phone rules (care/utils/models/validators.py).
var (
	mobileRe   = regexp.MustCompile(`^\+91[6-9]\d{9}$`)
	landlineRe = regexp.MustCompile(`^\+91[2-9]\d{7,9}$`)
	usernameRe = regexp.MustCompile(`^[a-z0-9_-]{3,150}$`)
	pincodeRe  = regexp.MustCompile(`^[1-9][0-9]{5}$`)
)

// IsMobile reports whether p (normalized) is an Indian mobile number.
func IsMobile(p string) bool { return mobileRe.MatchString(p) }

// Check returns the problems with the answers by field ("facility.phone"), in plain words.
// With complete false, empty fields are not reported: Hello saves answers one screen at a time.
func (a Answers) Check(complete bool) map[string]string {
	e := map[string]string{}
	need := func(field, value, msg string) bool {
		if value == "" {
			if complete {
				e[field] = msg
			}
			return false
		}
		return true
	}
	if a.Language != "" && !oneOf(a.Language, Languages...) {
		e["language"] = "Choose one of the languages."
	}
	if need("template", a.Template, "Choose what this box is for.") && Get(a.Template) == nil {
		e["template"] = "Choose what this box is for."
	}
	f := a.Facility
	noun := "clinic"
	if t := Get(a.Template); t != nil {
		noun = t.Noun
	}
	if need("facility.name", f.Name, "Enter the name of your "+noun+".") {
		if n := len([]rune(f.Name)); n < 2 || n > 100 {
			e["facility.name"] = "Use 2 to 100 characters."
		}
	}
	r := Region()
	if need("facility.state", f.State, "Choose a state.") && !r.has(f.State) {
		e["facility.state"] = "Choose a state from the list."
	}
	if need("facility.district", f.District, "Choose a district.") && r.has(f.State) && !r.hasDistrict(f.State, f.District) {
		e["facility.district"] = "Choose a district in " + f.State + " from the list."
	}
	if need("facility.pincode", f.Pincode, "Enter the 6-digit pincode.") && !pincodeRe.MatchString(f.Pincode) {
		e["facility.pincode"] = "Enter the 6-digit pincode, like 682001."
	}
	if need("facility.phone", f.Phone, "Enter a phone number.") && !mobileRe.MatchString(f.Phone) && !landlineRe.MatchString(f.Phone) {
		e["facility.phone"] = "Enter a 10-digit mobile number, or a landline with its STD code."
	}
	if len(f.Address) > 1000 {
		e["facility.address"] = "Keep the address under 1,000 characters."
	}
	ac := a.Account
	if need("account.first_name", ac.FirstName, "Enter your first name.") && len(ac.FirstName) > 150 {
		e["account.first_name"] = "Use at most 150 characters."
	}
	if need("account.last_name", ac.LastName, "Enter your last name.") && len(ac.LastName) > 150 {
		e["account.last_name"] = "Use at most 150 characters."
	}
	if need("account.phone", ac.Phone, "Enter your mobile number.") && !mobileRe.MatchString(ac.Phone) {
		e["account.phone"] = "Enter a 10-digit mobile number."
	}
	if need("account.username", ac.Username, "Choose a username.") && !usernameRe.MatchString(ac.Username) {
		e["account.username"] = "Use 3 or more letters, numbers, - or _."
	}
	if ac.Email != "" {
		if m, err := mail.ParseAddress(ac.Email); err != nil || m.Address != ac.Email || !strings.Contains(ac.Email[strings.LastIndex(ac.Email, "@"):], ".") {
			e["account.email"] = "Enter a valid email, or leave it empty."
		}
	}
	if ac.Gender != "" && !oneOf(ac.Gender, Genders...) {
		e["account.gender"] = "Choose one of the options."
	}
	return e
}

//go:embed regions/in.json
var regionJSON []byte

// Regions are the states and districts Hello offers (from ohcnetwork/care_onboarding_fe, MIT).
type Regions struct {
	Country        string `json:"country"`
	PhoneExample   string `json:"phone_example"`
	PincodePattern string `json:"pincode_pattern"`
	States         []struct {
		Name      string   `json:"name"`
		Kind      string   `json:"kind"`
		Districts []string `json:"districts"`
		Aliases   []string `json:"aliases,omitempty"`
	} `json:"states"`
}

// Region returns the regions of India, the one country Hello knows for now.
var Region = sync.OnceValue(func() *Regions {
	var r Regions
	if err := json.Unmarshal(regionJSON, &r); err != nil {
		panic(err)
	}
	return &r
})

func (r *Regions) has(state string) bool { return r.canonState(state) != "" }

func (r *Regions) canonState(state string) string {
	for _, s := range r.States {
		if strings.EqualFold(s.Name, state) {
			return s.Name
		}
	}
	return ""
}

func (r *Regions) hasDistrict(state, district string) bool {
	return r.canonDistrict(state, district) != ""
}

func (r *Regions) canonDistrict(state, district string) string {
	for _, s := range r.States {
		if strings.EqualFold(s.Name, state) {
			for _, d := range s.Districts {
				if strings.EqualFold(d, district) {
					return d
				}
			}
		}
	}
	return ""
}

// Aliases are other names of a state's organisation in Care (a Care set up by
// care_onboarding_fe has "Delhi (NCT)").
func (r *Regions) Aliases(state string) []string {
	for _, s := range r.States {
		if s.Name == state {
			return s.Aliases
		}
	}
	return nil
}
