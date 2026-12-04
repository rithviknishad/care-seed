package setup

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

//go:embed templates
var templateFS embed.FS

// Template is one solution (templates/<id>.yaml): what Hello sets up in Care for it.
type Template struct {
	ID       string `yaml:"id" json:"id"`
	Order    int    `yaml:"order" json:"-"`
	Label    string `yaml:"label" json:"label"`
	Noun     string `yaml:"noun" json:"noun"` // "clinic": "What is your clinic called?"
	Summary  string `yaml:"summary" json:"summary"`
	Icon     string `yaml:"icon" json:"icon"` // a lucide icon name
	Facility struct {
		CareType    string `yaml:"care_type" json:"care_type"`
		Placeholder string `yaml:"placeholder" json:"placeholder"`
	} `yaml:"facility" json:"facility"`
	Departments []Department      `yaml:"departments" json:"departments"`
	Locations   []Location        `yaml:"locations" json:"locations"`
	Roles       []Role            `yaml:"roles" json:"roles"`
	Services    []Service         `yaml:"services" json:"services"`
	Packs       []string          `yaml:"packs" json:"packs"`
	Prices      bool              `yaml:"prices" json:"prices"`
	Settings    map[string]string `yaml:"care_settings" json:"care_settings"`
	HiddenNav   []string          `yaml:"hidden_nav_items" json:"hidden_nav_items"`
	Finish      struct {
		Primary   Action `yaml:"primary" json:"primary"`
		Secondary Action `yaml:"secondary" json:"secondary"`
	} `yaml:"finish" json:"finish"`

	// PackData holds the packs' files by name ("forms/clinic-basic"), for the setup script.
	PackData map[string]json.RawMessage `yaml:"-" json:"pack_data"`
}

type Department struct {
	Key         string `yaml:"key" json:"key"`
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description" json:"description"`
}

type Location struct {
	Name        string     `yaml:"name" json:"name"`
	Form        string     `yaml:"form" json:"form"` // Care's codes: ro room, wa ward, bd bed
	Mode        string     `yaml:"mode" json:"mode"` // kind or instance
	Departments []string   `yaml:"departments" json:"departments"`
	Children    []Location `yaml:"children" json:"children"`
}

// Role is a job offered on the team screen. It maps to a Care system role (CareRole) or to a
// custom role from a roles/<Custom> pack. Department is a department key, or "root" for the
// facility's Administration organisation.
type Role struct {
	Key        string `yaml:"key" json:"key"`
	Label      string `yaml:"label" json:"label"`
	CareRole   string `yaml:"care_role" json:"care_role,omitempty"`
	Custom     string `yaml:"custom" json:"custom,omitempty"`
	Department string `yaml:"department" json:"department"`
}

type Service struct {
	Name         string   `yaml:"name" json:"name"`
	InternalType string   `yaml:"internal_type" json:"internal_type"`
	Locations    []string `yaml:"locations" json:"locations"`
	Department   string   `yaml:"department" json:"department"`
}

type Action struct {
	Label string `yaml:"label" json:"label"`
	Icon  string `yaml:"icon" json:"icon,omitempty"`
	Path  string `yaml:"path" json:"path"` // {facility} is the facility's id
}

var templates = mustLoadTemplates()

func mustLoadTemplates() map[string]*Template {
	t, err := loadTemplates(templateFS)
	if err != nil {
		panic(err)
	}
	return t
}

func loadTemplates(fsys fs.FS) (map[string]*Template, error) {
	out := map[string]*Template{}
	names, err := fs.Glob(fsys, "templates/*.yaml")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		b, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, err
		}
		var t Template
		dec := yaml.NewDecoder(strings.NewReader(string(b)))
		dec.KnownFields(true)
		if err := dec.Decode(&t); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		t.PackData = map[string]json.RawMessage{}
		for _, p := range t.Packs {
			raw, err := fs.ReadFile(fsys, path.Join("templates/packs", p+".json"))
			if err != nil {
				return nil, fmt.Errorf("%s: pack %s: %w", name, p, err)
			}
			if !json.Valid(raw) {
				return nil, fmt.Errorf("%s: pack %s is not valid JSON", name, p)
			}
			t.PackData[p] = raw
		}
		if err := t.check(); err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		out[t.ID] = &t
	}
	return out, nil
}

// check catches mistakes in a template before a box finds them.
func (t *Template) check() error {
	if t.ID == "" || t.Label == "" || t.Noun == "" || t.Facility.CareType == "" {
		return fmt.Errorf("id, label, noun and facility.care_type are needed")
	}
	depts := map[string]bool{"root": true}
	for _, d := range t.Departments {
		depts[d.Key] = true
	}
	var checkLoc func(l Location) error
	locs := map[string]bool{}
	checkLoc = func(l Location) error {
		locs[l.Name] = true
		if !oneOf(l.Form, "si", "bu", "wi", "wa", "lvl", "co", "ro", "bd", "ve", "ho", "ca", "rd", "area", "jdn", "vi") {
			return fmt.Errorf("location %s: form %q is not one of Care's", l.Name, l.Form)
		}
		if !oneOf(l.Mode, "kind", "instance") {
			return fmt.Errorf("location %s: mode must be kind or instance", l.Name)
		}
		for _, d := range l.Departments {
			if !depts[d] {
				return fmt.Errorf("location %s: no department %q", l.Name, d)
			}
		}
		for _, c := range l.Children {
			if err := checkLoc(c); err != nil {
				return err
			}
		}
		return nil
	}
	for _, l := range t.Locations {
		if err := checkLoc(l); err != nil {
			return err
		}
	}
	if len(t.Roles) == 0 {
		return fmt.Errorf("no roles")
	}
	for _, r := range t.Roles {
		if (r.CareRole == "") == (r.Custom == "") {
			return fmt.Errorf("role %s: give care_role or custom", r.Key)
		}
		if r.Custom != "" && t.PackData["roles/"+r.Custom] == nil {
			return fmt.Errorf("role %s: pack roles/%s is not in packs", r.Key, r.Custom)
		}
		if !depts[r.Department] {
			return fmt.Errorf("role %s: no department %q", r.Key, r.Department)
		}
	}
	for _, s := range t.Services {
		if !depts[s.Department] {
			return fmt.Errorf("service %s: no department %q", s.Name, s.Department)
		}
		for _, l := range s.Locations {
			if !locs[l] {
				return fmt.Errorf("service %s: no location %q", s.Name, l)
			}
		}
	}
	for k := range t.Settings {
		if !strings.HasPrefix(k, "REACT_") {
			return fmt.Errorf("care_settings: %s does not start with REACT_", k)
		}
	}
	return nil
}

func oneOf(s string, options ...string) bool {
	for _, o := range options {
		if s == o {
			return true
		}
	}
	return false
}

// Templates returns the solutions in their order.
func Templates() []*Template {
	out := make([]*Template, 0, len(templates))
	for _, t := range templates {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Order < out[j].Order })
	return out
}

// Get returns the template with id, or nil.
func Get(id string) *Template { return templates[id] }

// Department returns the name of the department with key ("root" is Administration).
func (t *Template) Department(key string) string {
	for _, d := range t.Departments {
		if d.Key == key {
			return d.Name
		}
	}
	return "Administration"
}

// Forms returns the titles of the template's questionnaires.
func (t *Template) Forms() []string {
	out := []string{}
	for name, raw := range t.PackData {
		if !strings.HasPrefix(name, "forms/") {
			continue
		}
		var p struct {
			Questionnaires []struct {
				Title string `json:"title"`
			} `json:"questionnaires"`
		}
		json.Unmarshal(raw, &p)
		for _, q := range p.Questionnaires {
			out = append(out, q.Title)
		}
	}
	return out
}

// Medicines returns the names (and prices, when the template sets prices) of its medicines.
func (t *Template) Medicines() []Medicine {
	out := []Medicine{}
	for name, raw := range t.PackData {
		if !strings.HasPrefix(name, "medicines/") {
			continue
		}
		var p struct {
			Medicines []Medicine `json:"medicines"`
		}
		json.Unmarshal(raw, &p)
		for _, m := range p.Medicines {
			if !t.Prices {
				m.Price = ""
			}
			out = append(out, m)
		}
	}
	return out
}

type Medicine struct {
	Name  string `json:"name"`
	Price string `json:"price,omitempty"`
}

// LocationNames lists the rooms, with their beds after them ("Observation Bed 1").
func (t *Template) LocationNames() (rooms, beds []string) {
	rooms, beds = []string{}, []string{}
	var walk func(ls []Location)
	walk = func(ls []Location) {
		for _, l := range ls {
			if l.Form == "bd" {
				beds = append(beds, l.Name)
			} else {
				rooms = append(rooms, l.Name)
			}
			walk(l.Children)
		}
	}
	walk(t.Locations)
	return rooms, beds
}
