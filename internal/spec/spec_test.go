package spec

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readFile(t *testing.T, path string) []byte {
	t.Helper()

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}

	return data
}

func exampleProfile(t *testing.T) *Profile {
	t.Helper()

	p, err := ParseProfile(readFile(t, "../../examples/slashdiablo/profile.json"))
	if err != nil {
		t.Fatalf("example profile: %v", err)
	}

	return p
}

// edit applies change to the example profile and returns it as JSON, so each
// test can break one thing.
func edit(t *testing.T, change func(map[string]interface{})) []byte {
	t.Helper()

	var doc map[string]interface{}
	if err := json.Unmarshal(readFile(t, "../../examples/slashdiablo/profile.json"), &doc); err != nil {
		t.Fatal(err)
	}

	change(doc)

	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}

	return data
}

func TestExamples(t *testing.T) {
	p := exampleProfile(t)

	if p.ID != "slashdiablo" || !p.Game.NeedsExpansion() || p.Launch.ExePath() != "Game.exe" {
		t.Errorf("unexpected profile: %+v", p)
	}

	m, err := ParseManifest(readFile(t, "../../examples/slashdiablo/manifest.json"), p)
	if err != nil {
		t.Fatalf("example manifest: %v", err)
	}

	if m.Files[0].FileMode() != ModeReplace {
		t.Errorf("default mode = %q, want replace", m.Files[0].FileMode())
	}
}

// Every server in the listing must be a valid profile named after its id, so
// a bad pull request fails CI.
func TestListing(t *testing.T) {
	files, err := filepath.Glob("../../servers/*.json")
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range files {
		if filepath.Base(path) == "index.json" {
			continue
		}

		p, err := ParseProfile(readFile(t, path))
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}

		if want := strings.TrimSuffix(filepath.Base(path), ".json"); p.ID != want {
			t.Errorf("%s: id %q does not match the file name", path, p.ID)
		}
	}
}

func TestLinks(t *testing.T) {
	p, err := ParseProfile(edit(t, func(d map[string]interface{}) {
		d["links"] = map[string]interface{}{"donate": "https://slashdiablo.net/donate", "support": "https://slashdiablo.net/help"}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if p.Links.Donate != "https://slashdiablo.net/donate" || p.Links.Support != "https://slashdiablo.net/help" {
		t.Errorf("links = %+v", p.Links)
	}

	// Links open in the browser, so they must be https; unknown ones are
	// refused rather than silently never shown.
	for _, links := range []map[string]interface{}{
		{"donate": "http://slashdiablo.net/donate"},
		{"donate": "javascript:alert(1)"},
		{"patreon": "https://patreon.com/slashdiablo"},
	} {
		if _, err := ParseProfile(edit(t, func(d map[string]interface{}) { d["links"] = links })); err == nil {
			t.Errorf("links %v accepted", links)
		}
	}
}

func TestProfileProblems(t *testing.T) {
	components := func(doc map[string]interface{}) []interface{} {
		return doc["components"].([]interface{})
	}
	settings := func(doc map[string]interface{}) []interface{} {
		return doc["settings"].([]interface{})
	}

	tests := []struct {
		name   string
		change func(map[string]interface{})
		want   string
	}{
		{
			"manifest on another host",
			func(d map[string]interface{}) {
				d["channels"].([]interface{})[0].(map[string]interface{})["manifest"] = "https://evil.example/manifest.json"
			},
			"not on one of the profile's hosts",
		},
		{
			"http news feed",
			func(d map[string]interface{}) { d["news"] = "http://slashdiablo.net/feed.json" },
			"",
		},
		{
			"unknown default version",
			func(d map[string]interface{}) { components(d)[0].(map[string]interface{})["default"] = "9.9.9" },
			"is not one of its versions",
		},
		{
			"required without a default",
			func(d map[string]interface{}) { components(d)[1].(map[string]interface{})["required"] = true },
			"needs a default",
		},
		{
			"required with conflicts",
			func(d map[string]interface{}) {
				c := components(d)[0].(map[string]interface{})
				c["required"] = true
				c["conflicts"] = []interface{}{components(d)[1].(map[string]interface{})["id"]}
			},
			"can't conflict with anything",
		},
		{
			"conflict with a required component",
			func(d map[string]interface{}) {
				components(d)[0].(map[string]interface{})["required"] = true
				components(d)[1].(map[string]interface{})["conflicts"] = []interface{}{components(d)[0].(map[string]interface{})["id"]}
			},
			"which is required",
		},
		{
			"conflict with unknown component",
			func(d map[string]interface{}) {
				components(d)[1].(map[string]interface{})["conflicts"] = []interface{}{"nope"}
			},
			"unknown component",
		},
		{
			"flag setting not allowed",
			func(d map[string]interface{}) {
				settings(d)[0].(map[string]interface{})["target"] = map[string]interface{}{"flag": "-nopk"}
			},
			"not in launch.allowedFlags",
		},
		{
			"setting on unknown component",
			func(d map[string]interface{}) { settings(d)[2].(map[string]interface{})["component"] = "nope" },
			"unknown component",
		},
		{
			"setting file with reserved name",
			func(d map[string]interface{}) {
				settings(d)[2].(map[string]interface{})["target"] = map[string]interface{}{"file": "con.cfg", "format": "bh", "key": "k"}
			},
			"reserved name",
		},
		{
			"ini setting without section",
			func(d map[string]interface{}) {
				target := settings(d)[6].(map[string]interface{})["target"].(map[string]interface{})
				delete(target, "section")
			},
			"need a section",
		},
		{
			"bool default of the wrong type",
			func(d map[string]interface{}) { settings(d)[6].(map[string]interface{})["default"] = "yes" },
			"true or false",
		},
		{
			"duplicate setting id",
			func(d map[string]interface{}) {
				settings(d)[1].(map[string]interface{})["id"] = settings(d)[0].(map[string]interface{})["id"]
			},
			"declared twice",
		},
		{
			"version named custom",
			func(d map[string]interface{}) {
				versions := components(d)[0].(map[string]interface{})["versions"].([]interface{})
				versions[0].(map[string]interface{})["id"] = "Custom"
				components(d)[0].(map[string]interface{})["default"] = "Custom"
			},
			"reserved",
		},
		{
			"report url on an undeclared host",
			func(d map[string]interface{}) {
				d["report"] = map[string]interface{}{"url": "https://reports.elsewhere.example/v1/report"}
			},
			"report.url: https://reports.elsewhere.example/v1/report is not on one of the profile's hosts",
		},
		{
			"report pattern taking a whole folder",
			func(d map[string]interface{}) { d["report"] = map[string]interface{}{"files": []interface{}{"logs/*"}} },
			"letter or digit",
		},
		{
			"report pattern with a wildcard folder",
			func(d map[string]interface{}) {
				d["report"] = map[string]interface{}{"files": []interface{}{"*/client.log"}}
			},
			"",
		},
		{
			"report pattern with brackets in the file name",
			func(d map[string]interface{}) {
				d["report"] = map[string]interface{}{"files": []interface{}{"logs/client[12].log"}}
			},
			"",
		},
		{
			"report pattern climbing out",
			func(d map[string]interface{}) {
				d["report"] = map[string]interface{}{"files": []interface{}{"../client.log"}}
			},
			"",
		},
		{
			"unknown field",
			func(d map[string]interface{}) { d["script"] = "calc.exe" },
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseProfile(edit(t, tt.change))
			if err == nil {
				t.Fatal("expected an error")
			}

			if tt.want != "" && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}
}

func TestProfileReportFiles(t *testing.T) {
	p, err := ParseProfile(edit(t, func(d map[string]interface{}) {
		d["report"] = map[string]interface{}{"files": []interface{}{"Mod_Debug*.log", "version.txt", "logs/net-??.log", "logs[old]/client.log"}}
	}))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Report.Files) != 4 || p.Report.Files[3] != "logs[old]/client.log" {
		t.Errorf("report.files = %v", p.Report.Files)
	}
}

func TestManifestProblems(t *testing.T) {
	p := exampleProfile(t)

	tests := []struct {
		name  string
		files string
		want  string
	}{
		{
			"case-insensitive duplicate",
			`[{"path":"Game.exe","size":1,"sha256":"` + strings.Repeat("0", 64) + `","urls":["https://slashdiablo.net/a"]},
			  {"path":"game.EXE","size":1,"sha256":"` + strings.Repeat("0", 64) + `","urls":["https://slashdiablo.net/b"]}]`,
			"same file on Windows",
		},
		{
			"download from another host",
			`[{"path":"Game.exe","size":1,"sha256":"` + strings.Repeat("0", 64) + `","urls":["https://evil.example/Game.exe"]}]`,
			"not on one of the profile's hosts",
		},
		{
			"reserved name",
			`[{"path":"data/aux.dll","mode":"delete"}]`,
			"reserved name",
		},
		{
			"trailing dot",
			`[{"path":"Game.exe.","mode":"delete"}]`,
			"ends with a dot",
		},
		{
			"climbs out",
			`[{"path":"../Game.exe","mode":"delete"}]`,
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			data := []byte(`{"schema":1,"server":"slashdiablo","version":"1","files":` + tt.files + `}`)

			_, err := ParseManifest(data, p)
			if err == nil {
				t.Fatal("expected an error")
			}

			if tt.want != "" && !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}

	other := []byte(`{"schema":1,"server":"resurgence","version":"1","files":[]}`)
	if _, err := ParseManifest(other, p); err == nil || !strings.Contains(err.Error(), "not \"slashdiablo\"") {
		t.Errorf("manifest for another server: %v", err)
	}
}

func TestBaseFilesRules(t *testing.T) {
	good := `{"schema":1,"id":"hf","name":"HF","version":1,"hosts":["files.example.com"],
	  "game":{"version":"1.14d","baseArchives":"link","baseFiles":[%s]},
	  "gateways":[{"name":"HF","host":"realm.example.com"}],
	  "channels":[{"id":"beta","name":"Beta","manifest":"https://files.example.com/beta/manifest.json"}]}`
	game := `{"path":"Game.exe","sha256":"631066c1649c4ea9ffe48bf97e24c00bca1f7a6759c21150f1a79982589adaaf"}`
	if _, err := ParseProfile([]byte(fmt.Sprintf(good, game))); err != nil {
		t.Errorf("good profile: %v", err)
	}
	for name, files := range map[string]string{
		"twice":        game + "," + strings.Replace(game, "Game.exe", "game.EXE", 1),
		"base archive": `{"path":"d2data.mpq","sha256":"631066c1649c4ea9ffe48bf97e24c00bca1f7a6759c21150f1a79982589adaaf"}`,
		"subfolder":    `{"path":"data/x.txt","sha256":"631066c1649c4ea9ffe48bf97e24c00bca1f7a6759c21150f1a79982589adaaf"}`,
		"bad hash":     `{"path":"Game.exe","sha256":"abc"}`,
		"reserved":     `{"path":"CON","sha256":"631066c1649c4ea9ffe48bf97e24c00bca1f7a6759c21150f1a79982589adaaf"}`,
		"trailing dot": `{"path":"Game.exe.","sha256":"631066c1649c4ea9ffe48bf97e24c00bca1f7a6759c21150f1a79982589adaaf"}`,
	} {
		if _, err := ParseProfile([]byte(fmt.Sprintf(good, files))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestManifestMustNotShipBaseFiles(t *testing.T) {
	p := &Profile{ID: "hf", Hosts: []string{"files.example.com"}, Game: Game{BaseFiles: []BaseFile{{Path: "Game.exe", SHA256: "631066c1649c4ea9ffe48bf97e24c00bca1f7a6759c21150f1a79982589adaaf"}}}}
	file := `{"path":"%s","size":1,"sha256":"631066c1649c4ea9ffe48bf97e24c00bca1f7a6759c21150f1a79982589adaaf","urls":["https://files.example.com/x"]}`
	doc := `{"schema":1,"server":"hf","version":"1","files":[%s]}`
	if _, err := ParseManifest([]byte(fmt.Sprintf(doc, fmt.Sprintf(file, "game.EXE"))), p); err == nil {
		t.Error("a manifest shipping a base file (other case) was accepted")
	}
	if _, err := ParseManifest([]byte(fmt.Sprintf(doc, fmt.Sprintf(file, "dbghelp.dll"))), p); err != nil {
		t.Errorf("a disjoint manifest: %v", err)
	}
}

func TestRecommended(t *testing.T) {
	parse := func(r map[string]interface{}) (*Profile, error) {
		return ParseProfile(edit(t, func(d map[string]interface{}) {
			d["settings"] = append(d["settings"].([]interface{}),
				map[string]interface{}{"id": "scale", "label": "Scale", "type": "int", "min": 1, "max": 4,
					"target": map[string]interface{}{"file": "a.ini", "format": "ini", "section": "S", "key": "scale"}},
				map[string]interface{}{"id": "filter", "label": "Filter", "type": "choice",
					"options": []interface{}{map[string]interface{}{"value": "a", "label": "A"}},
					"target":  map[string]interface{}{"file": "a.ini", "format": "ini", "section": "S", "key": "filter"}},
				map[string]interface{}{"id": "title", "label": "Title", "type": "string", "maxLength": 4,
					"target": map[string]interface{}{"file": "a.ini", "format": "ini", "section": "S", "key": "title"}},
			)
			d["recommended"] = r
		}))
	}
	components := func(id, version string) map[string]interface{} {
		return map[string]interface{}{"components": map[string]interface{}{id: version}}
	}
	setting := func(id string, v interface{}) map[string]interface{} {
		return map[string]interface{}{"settings": map[string]interface{}{id: v}}
	}

	p, err := parse(map[string]interface{}{
		"components": map[string]interface{}{"maphack": "1.9.9", "hd": "3.0", "d2gl": ""},
		"settings":   map[string]interface{}{"windowed": false, "reveal-map": true, "scale": 2, "filter": "a", "title": "abcd"},
		"instances":  1,
		"dep":        true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if r := p.Recommended; r == nil || r.Components["hd"] != "3.0" || r.Settings["reveal-map"] != true || r.Instances != 1 || !r.DEP {
		t.Errorf("recommended = %+v", r)
	}
	if exampleProfile(t).Recommended != nil {
		t.Error("a profile without the field has a recommendation")
	}

	for name, tt := range map[string]struct {
		r    map[string]interface{}
		want string
	}{
		"empty":               {map[string]interface{}{}, ""},
		"empty components":    {map[string]interface{}{"components": map[string]interface{}{}}, ""},
		"empty settings":      {map[string]interface{}{"settings": map[string]interface{}{}}, ""},
		"unknown part":        {map[string]interface{}{"channel": "live"}, ""},
		"dep false":           {map[string]interface{}{"dep": false}, ""},
		"unknown component":   {components("nope", "1"), "unknown component"},
		"bad component id":    {components("No Such", "1"), ""},
		"unknown version":     {components("maphack", "9.9.9"), "no version"},
		"custom":              {components("maphack", "custom"), "no version"},
		"unknown setting":     {setting("nope", true), "unknown setting"},
		"bool as text":        {setting("windowed", "yes"), "true or false"},
		"int as bool":         {setting("scale", true), "whole number"},
		"int with a fraction": {setting("scale", 1.5), ""},
		"int out of range":    {setting("scale", 5), "outside min/max"},
		"unknown option":      {setting("filter", "b"), "not one of the options"},
		"text too long":       {setting("title", "abcde"), "longer than 4"},
		"text with a comment": {setting("title", "a;b"), "comment marker"},
		"null":                {setting("windowed", nil), ""},
		"no boxes":            {map[string]interface{}{"instances": 0}, ""},
		"too many boxes":      {map[string]interface{}{"instances": 16}, "launch.maxInstances"},
		"conflict": {map[string]interface{}{
			"components": map[string]interface{}{"hd": "3.0", "d2gl": "1.3.3"}}, "conflicts with"},
		"setting of a component recommended off": {map[string]interface{}{
			"components": map[string]interface{}{"maphack": ""},
			"settings":   map[string]interface{}{"reveal-map": true}}, "recommended off"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := parse(tt.r)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not mention %q", err, tt.want)
			}
		})
	}

	if _, err := ParseProfile(edit(t, func(d map[string]interface{}) {
		c := d["components"].([]interface{})[0].(map[string]interface{})
		c["required"] = true
		d["recommended"] = components("maphack", "")
	})); err == nil || !strings.Contains(err.Error(), "can't be off") {
		t.Errorf("a required component recommended off: %v", err)
	}
}
