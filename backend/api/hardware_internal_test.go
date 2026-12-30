package api

import (
	"slices"
	"testing"
)

func TestHardwareChecks(t *testing.T) {
	files := classifyHardware([]string{
		"README.md", "pcb/board.kicad_pcb", "pcb/board.kicad_sch", "gerbers/board-F_Cu.gtl", "gerbers/board-B_Cu.gbl",
		"firmware/main.ino", "case/case.stl", ".github/workflows/x.yml",
	})
	if !slices.Equal(files.Gerbers, []string{"gerbers/"}) || files.Counts["pcb"] != 2 || !slices.Equal(files.Firmware, []string{"firmware/main.ino"}) {
		t.Errorf("classified: %+v", files)
	}
	status := func(checks []check) map[string]string {
		out := map[string]string{}
		for _, c := range checks {
			out[c.ID] = c.Status
			if c.Fraud {
				t.Errorf("%s sends ships to the fraud check", c.ID)
			}
		}
		return out
	}
	got := status(hardwareChecks(&hardwareReportJSON{Files: files}, "# Lamp\n![it](lamp.png)"))
	want := map[string]string{"hw_design_files": "pass", "hw_pcb_source": "pass", "hw_gerbers": "pass", "hw_cad_source": "fail", "hw_readme_images": "pass"}
	if !mapsEqual(got, want) {
		t.Errorf("a board with an STL case: %v, want %v", got, want)
	}

	// Only meshes, but an Onshape link is CAD source.
	meshes := classifyHardware([]string{"README.md", "thing.stl"})
	got = status(hardwareChecks(&hardwareReportJSON{Files: meshes}, "Model: https://cad.onshape.com/documents/abc"))
	if got["hw_cad_source"] != "pass" || got["hw_readme_images"] != "fail" {
		t.Errorf("meshes with Onshape: %v", got)
	}
	got = status(hardwareChecks(&hardwareReportJSON{Files: classifyHardware([]string{"README.md", "src/main.ts"})}, ""))
	if got["hw_design_files"] != "fail" || got["hw_pcb_source"] != "" {
		t.Errorf("no design files: %v", got)
	}
	if hardwareChecks(nil, "") != nil {
		t.Error("checks without GitHub's files")
	}
	if got := fartURL("https://github.com/someone/lamp"); got != "https://fart.hackclub.com/someone/lamp" {
		t.Errorf("FART: %q", got)
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}
