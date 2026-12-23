package api

// What's in a hardware project's repo, for its reviewers: the design files
// (PCB, gerbers, CAD, meshes), firmware and pictures in the README. The file
// kinds are
// Fallen's and Fabricate's (hackclub/fallen, hackclub/halflife). None of
// these checks send a ship to the fraud check: they say what to look at.
//
// FART (fart.hackclub.com) shows a GitHub repo's boards, schematics and 3D
// models in the browser and runs KiCad's design and electrical rule checks,
// so the review page links to it for every hardware ship on GitHub.

import (
	"context"
	"errors"
	"log"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/scherepi/crossroads-backend/github"
)

var (
	hwPCBSource = regexp.MustCompile(`(?i)\.(?:kicad_pcb|kicad_sch|kicad_pro|brd|sch|pcbdoc|schdoc|prjpcb|epro2?|eprj2?|epru|fzz|lch|dip)$`)
	hwGerbers   = regexp.MustCompile(`(?i)gerber|\.(?:gbr|gtl|gbl|gto|gbo|gts|gbs|gko|gm1|drl|xln)$`)
	hwSTEP      = regexp.MustCompile(`(?i)\.(?:step|stp)$`)
	hwCADSource = regexp.MustCompile(`(?i)\.(?:f3d|f3z|fcstd|scad|blend|sldprt|sldasm|ipt|iam|skp|3dm|shapr|onshape)$`)
	hwMesh      = regexp.MustCompile(`(?i)\.(?:stl|3mf|obj)$`)
	hwFirmware  = regexp.MustCompile(`(?i)\.(?:ino|c|cc|cpp|h|hpp|py|rs|go|zig|s|asm|v|sv|vhd|vhdl)$|(?:^|/)(?:platformio\.ini|CMakeLists\.txt|Cargo\.toml|sdkconfig)$`)
	hwOnshape   = regexp.MustCompile(`(?i)cad\.onshape\.com`)
	hwImage     = regexp.MustCompile(`(?i)!\[[^\]]*\]\([^)]+\)|<img\b`)
)

// hardwareFilesJSON is a hardware repo's files, by kind. Each list is cut to
// hardwareFilesShown; Counts has how many there were.
type hardwareFilesJSON struct {
	PCB      []string       `json:"pcb"` // board and schematic sources
	Gerbers  []string       `json:"gerbers"`
	STEP     []string       `json:"step"`
	CAD      []string       `json:"cad"` // CAD sources: Fusion, FreeCAD, OpenSCAD…
	Meshes   []string       `json:"meshes"`
	Firmware []string       `json:"firmware"`
	Counts   map[string]int `json:"counts"`
}

const hardwareFilesShown = 12

// hardwareReportJSON is the hardware side of a ship's evidence: null for a
// software project, and for one that isn't on GitHub.
type hardwareReportJSON struct {
	Files hardwareFilesJSON `json:"files"`
	// The README links an Onshape document (CAD source that isn't a file).
	Onshape bool `json:"onshape"`
	// The README shows pictures.
	ReadmeImages bool `json:"readme_images"`
	// FART's page for the repo: boards, schematics and models in the
	// browser, and KiCad's rule checks.
	FartURL string `json:"fart_url"`
	// How many files the repo has in all.
	Total int `json:"total"`
}

// fartURL is FART's page for a GitHub repo.
func fartURL(repoURL string) string {
	owner, repo, ok := github.ParseRepo(repoURL)
	if !ok {
		return ""
	}
	return "https://fart.hackclub.com/" + url.PathEscape(owner) + "/" + url.PathEscape(repo)
}

// classifyHardware sorts a repo's files by kind. Files under a folder that
// starts with a dot (.github) don't count. A STEP file is a CAD export unless
// the repo has a board, where it's most likely the board's 3D model; it's
// listed under STEP either way.
func classifyHardware(files []string) hardwareFilesJSON {
	out := hardwareFilesJSON{PCB: []string{}, Gerbers: []string{}, STEP: []string{}, CAD: []string{}, Meshes: []string{}, Firmware: []string{}, Counts: map[string]int{}}
	add := func(kind string, list *[]string, file string) {
		out.Counts[kind]++
		if len(*list) < hardwareFilesShown {
			*list = append(*list, file)
		}
	}
	gerberFolders := map[string]bool{}
	for _, file := range files {
		if strings.HasPrefix(file, ".") || strings.Contains(file, "/.") {
			continue
		}
		base := path.Base(file)
		switch {
		case hwPCBSource.MatchString(base):
			add("pcb", &out.PCB, file)
		case hwGerbers.MatchString(file) && strings.EqualFold(path.Ext(base), ".zip"):
			add("gerbers", &out.Gerbers, file)
		case hwGerbers.MatchString(file):
			// A folder of layers is one entry: the layers say nothing more.
			if dir := path.Dir(file); !gerberFolders[dir] {
				gerberFolders[dir] = true
				add("gerbers", &out.Gerbers, dir+"/")
			}
		case hwSTEP.MatchString(base):
			add("step", &out.STEP, file)
		case hwCADSource.MatchString(base):
			add("cad", &out.CAD, file)
		case hwMesh.MatchString(base):
			add("meshes", &out.Meshes, file)
		case hwFirmware.MatchString(file):
			add("firmware", &out.Firmware, file)
		}
	}
	return out
}

// hardwareEvidence reads a hardware project's files. Nil if the repo isn't on GitHub or GitHub couldn't be
// asked (the GitHub checks say why).
func (a *API) hardwareEvidence(ctx context.Context, repoURL string) *hardwareReportJSON {
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	files, err := a.GitHub.Files(ctx, repoURL, "HEAD", true)
	if err != nil {
		if !errors.Is(err, github.ErrNotFound) {
			log.Printf("files in %s: %v", repoURL, err)
		}
		return nil
	}
	report := &hardwareReportJSON{Files: classifyHardware(files), FartURL: fartURL(repoURL), Total: len(files)}
	return report
}

// hardwareChecks are the checks on a hardware repo, given its files (nil
// when GitHub couldn't say) and README.
func hardwareChecks(hw *hardwareReportJSON, readme string) []check {
	if hw == nil {
		return nil
	}
	hw.Onshape = hwOnshape.MatchString(readme)
	hw.ReadmeImages = hwImage.MatchString(readme)
	f := hw.Files
	pcb, gerbers, step, cad, meshes := f.Counts["pcb"] > 0, f.Counts["gerbers"] > 0, f.Counts["step"] > 0, f.Counts["cad"] > 0 || hw.Onshape, f.Counts["meshes"] > 0
	var checks []check

	design := check{ID: "hw_design_files", Name: "Has design files", Severity: "warn", Status: passIf(pcb || gerbers || step || cad || meshes)}
	if design.Status == "fail" {
		design.Summary = "No PCB, gerbers or 3D models in the repo. Hardware is reviewed on what was designed: ask for the design files."
	}
	checks = append(checks, design)

	if pcb || gerbers {
		source := check{ID: "hw_pcb_source", Name: "PCB source files", Severity: "warn", Status: passIf(pcb)}
		if !pcb {
			source.Summary = "Gerbers but no board or schematic source (KiCad, EasyEDA…). Gerbers alone can't show it's their design."
		}
		made := check{ID: "hw_gerbers", Name: "Gerbers", Severity: "info", Status: passIf(gerbers)}
		if !gerbers {
			made.Summary = "No gerbers, so the board can't be made as it is."
		}
		checks = append(checks, source, made)
	}
	if step || cad || meshes {
		c := check{ID: "hw_cad_source", Name: "CAD source", Severity: "warn", Status: passIf(cad || step && !pcb)}
		switch {
		case c.Status == "pass":
		case meshes && !step:
			c.Summary = "Only meshes (STL, 3MF): no CAD source or STEP. Meshes are easy to download, so check the models are theirs."
		default:
			c.Summary = "No CAD source (Fusion, FreeCAD, OpenSCAD, an Onshape link…) for the 3D models."
		}
		checks = append(checks, c)
	}

	images := check{ID: "hw_readme_images", Name: "README has pictures", Severity: "warn", Status: passIf(hw.ReadmeImages)}
	if !hw.ReadmeImages {
		images.Summary = "No pictures in the README: no renders, board or build to see."
	}
	return append(checks, images)
}
