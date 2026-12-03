package api

import "testing"

func TestIsCADOnly(t *testing.T) {
	cases := []struct {
		name  string
		files []string
		demo  string
		want  bool
	}{
		{"models and pictures", []string{"README.md", "LICENSE", "stand.STEP", "stand.stl", "img/render.png"}, "", true},
		{"OpenSCAD", []string{"README.md", "box.scad"}, "", true},
		{"print files and a BOM", []string{"parts/a.3mf", "parts/a.gcode", "bom.csv", ".github/workflows/x.yml"}, "", true},
		{"only a README, shared on Onshape", []string{"README.md", "photo.jpg"}, "https://cad.onshape.com/documents/abc", true},
		{"only a README, shared on Printables", []string{"README.md"}, "https://www.printables.com/model/123", true},
		{"only a README and a video", []string{"README.md"}, "https://youtube.com/watch?v=x", false},
		{"nothing at all", nil, "", false},
		{"a board", []string{"README.md", "case.stl", "pcb/board.kicad_pcb"}, "", false},
		{"firmware", []string{"README.md", "case.step", "firmware/main.ino"}, "", false},
		{"a model and a script", []string{"model.stl", "slice.py"}, "", false},
		{"code shared on Onshape", []string{"src/main.rs"}, "https://cad.onshape.com/documents/abc", false},
		{"a host that only looks like one", []string{"README.md"}, "https://notonshape.com/x", false},
		{"dotfiles in folders", []string{"models/.DS_Store", "models/a.stl", ".gitignore"}, "", true},
	}
	for _, c := range cases {
		if got := isCADOnly(c.files, c.demo); got != c.want {
			t.Errorf("%s: isCADOnly(%q, %q) = %v, want %v", c.name, c.files, c.demo, got, c.want)
		}
	}
}
