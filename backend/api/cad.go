package api

// Hardware projects that are only CAD (3D models and drawings, no PCB and no
// code) get the category "cad", so reviewers can pick them out of the
// hardware queue. It's worked out from the repo's files each time a hardware
// project ships, and when a reviewer moves a ship to the hardware queue.

import (
	"context"
	"errors"
	"log"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/scherepi/crossroads-backend/github"
)

// The category hardware projects that are only CAD have. Makers can't pick
// it, and software projects can't have it.
const cadCategory = "cad"

// cadExtensions are CAD, 3D model and 3D printing files.
var cadExtensions = map[string]bool{
	".step": true, ".stp": true, ".iges": true, ".igs": true, ".stl": true, ".3mf": true, ".obj": true, ".amf": true,
	".f3d": true, ".f3z": true, ".fcstd": true, ".scad": true, ".sldprt": true, ".sldasm": true, ".slddrw": true,
	".ipt": true, ".iam": true, ".idw": true, ".dwg": true, ".dxf": true, ".x_t": true, ".x_b": true, ".sat": true,
	".skp": true, ".3dm": true, ".blend": true, ".prt": true, ".catpart": true, ".catproduct": true,
	".gcode": true, ".bgcode": true,
}

// asideExtensions are files any project can have that say nothing about
// what it is: docs, pictures, videos, spreadsheets (a bill of materials),
// settings and archives.
var asideExtensions = map[string]bool{
	".md": true, ".markdown": true, ".txt": true, ".rst": true, ".pdf": true,
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".svg": true, ".bmp": true, ".heic": true, ".tif": true, ".tiff": true,
	".mp4": true, ".mov": true, ".webm": true, ".mkv": true, ".avi": true,
	".csv": true, ".xlsx": true, ".xls": true, ".ods": true,
	".json": true, ".yml": true, ".yaml": true, ".toml": true, ".ini": true, ".cfg": true,
	".zip": true, ".7z": true, ".rar": true,
}

// cadHosts are sites CAD models are shared on: a demo link to one counts as
// a CAD file.
var cadHosts = []string{
	"onshape.com", "autodesk360.com", "autodesk.com", "printables.com", "thingiverse.com", "makerworld.com",
	"grabcad.com", "tinkercad.com", "cults3d.com", "thangs.com",
}

// isCADOnly says whether a repo with these files, and this demo link, is only
// CAD: at least one CAD file (or a demo on a CAD site), and nothing besides
// CAD files and files any project has. A PCB, firmware or any other code
// means it isn't. Files with no extension (a LICENSE) and anything under a
// folder starting with a dot (.github) don't count either way.
func isCADOnly(files []string, demoURL string) bool {
	cad := false
	if u, err := url.Parse(demoURL); err == nil {
		host := strings.ToLower(u.Hostname())
		for _, h := range cadHosts {
			if host == h || strings.HasSuffix(host, "."+h) {
				cad = true
			}
		}
	}
	for _, file := range files {
		if strings.HasPrefix(file, ".") || strings.Contains(file, "/.") {
			continue
		}
		switch ext := strings.ToLower(path.Ext(file)); {
		case cadExtensions[ext]:
			cad = true
		case ext == "" || asideExtensions[ext]:
		default:
			return false
		}
	}
	return cad
}

// cadOnly is isCADOnly for a project: nil if it can't be told, because the
// repo isn't on GitHub, is private, or GitHub couldn't be asked (which is
// logged).
func (a *API) cadOnly(ctx context.Context, repoURL, demoURL string) *bool {
	if _, _, ok := github.ParseRepo(repoURL); !ok || a.GitHub == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	files, err := a.GitHub.Files(ctx, repoURL, "HEAD", true)
	if err != nil {
		if !errors.Is(err, github.ErrNotFound) {
			log.Printf("files in %s: %v", repoURL, err)
		}
		return nil
	}
	return new(isCADOnly(files, demoURL))
}

// hardwareCategory is the category a hardware project has if it's only CAD
// or not.
func hardwareCategory(cadOnly bool) *string {
	if cadOnly {
		return new(cadCategory)
	}
	return nil
}
