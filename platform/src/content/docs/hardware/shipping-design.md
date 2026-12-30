---
title: "Shipping Your Hardware Project"
---

Once you're done designing your project, you have to organize it all and ship it. Here's how to do that, step by step.

## 1. Make sure you have all of your project files

First, check that all of your project's files are actually in the repository. Commonly that's: your CAD, your PCB files, firmware, and wiring diagram, whichever of these your project has.

For CAD, include a .STEP file of every part and of the complete assembly, plus the source: the .f3z or .f3d files for Fusion, a public link in your README for Onshape and other online editors.

If your project is on the simpler side (e.g. a macropad) or is a handheld device (e.g. an MP3 player or a wristwatch), it needs a fitting enclosure designed in CAD.

For a PCB, include the source files (for KiCad that's the .kicad_pro, .kicad_sch and .kicad_pcb, for EasyEDA export all files from EasyEDA Pro) and your gerbers in a .zip file.

With all of them there, other people can actually build your project.

Right now, it probably looks something like this:

![A repository with CAD, PCB and firmware files all mixed together at the top level](https://cdn.hackclub.com/019faa27-0dd7-78d7-ab11-79af1ad1b14e/paste-1785266113485.png)

_It's really hard to tell all the different files apart!_

## 2. Organize the files

Next, organize all those files. We recommend making three folders: `cad`, `pcb` and `firmware`.

Drag and drop each file into its folder. Here's an example of what that should look like:

![The same repository with the files sorted into CAD, PCB and firmware folders](https://cdn.hackclub.com/019faa2b-5bd4-7d82-a47d-3a43fd08760c/paste-1785266395604.png)

_The same files, organized this time._

## 3. Make a bill of materials

The next step is a bill of materials (BOM): a list of every part and material needed to build your project. Include all the components, modules and any other parts you need.

Write it by hand. Don't copy over the BOM your PCB editor exports, it lists every single component on the board, but not what you'll actually buy.


Each item in your BOM must include:
- the name/model of the item
- price in **USD**
- a link to the product page, where you plan to buy it
- For components whose purpose isn't immediately obvious: a short explanation of why it's needed

If you have 3D-printed parts (like a case) and want them printed through Printing Legion, add them too: calculate with 50$/kg of filament used.

Add a line for the total price of all parts needed in USD.

Save it as a **CSV** (comma-separated values) file. It's plain text and opens on almost every platform.

**Your bill of materials must be located in the root of your repository, named `BOM.csv`**, so it's easy to find for others who want to recreate your project.

![An example bill of materials listing parts, quantities, prices and links](https://cdn.hackclub.com/019faa3a-e3a5-7762-83fe-26dee71aaaea/paste-1785267413776.png)


You can make your own, or start from [this template](https://docs.google.com/spreadsheets/d/1maI6o3gMH7iFf2YkcOIJNg3B32JRLoNRscTOKz6hCpg/edit?usp=sharing).

It's tempting to skip this step, but it makes ordering your parts much easier later.

## 4. Write a README.md

The README.md is what ties your project together. It should have a short description of your project (what it does, how it works and why you made it) and screenshots of it. The more complex your project is, the more detailed your README should be.

If you used AI in any part of your project (e.g. firmware), you must declare it in a dedicated section here, so people have an idea of what you did yourself.

Here's an example:

![An example project README with a description and photos of the finished board](https://cdn.hackclub.com/019faa3b-b681-71a1-845d-163630397f07/paste-1785267467646.png)

If your project has a PCB, include screenshots of:
- Your schematic
- Your PCB layout in the PCB editor

Every project also needs a screenshot of the full assembly, depending on what your project has:
- PCB only: your board in the 3D viewer, with the component 3D models showing
- CAD only: your complete model in your CAD software
- CAD + PCB: import your PCB's 3D model into your CAD software and screenshot the whole assembly, with the board sitting in its case or enclosure

You can put assets (for example the screenshots in your README) into an `assets` folder.

If your project requires assembly, make sure to include a section on it! Ideally, people who have never heard of your project should be able to recreate it just by reading that section along with the rest of your README and BOM.

Need more inspiration? These projects have great READMEs:
- https://github.com/Jacube1234/GD-Hackpad
- https://github.com/Gabouin/perdican
- https://github.com/Gusus169/INERTIA-102-The-Mechanical-Keyboard
- https://github.com/cheezospheal/midi


You can also add this snippet to your README. It adds a button that opens your repository's PCB in KiCanvas, a website for quickly viewing your schematic and PCB in the browser. Replace `<OWNER>` and `<REPOSITORY>` with your GitHub username and repository name:

```
[![View PCB on KiCanvas](https://hack.club/pcb-badge)](https://kicanvas.org/?repo=https://github.com/<OWNER>/<REPOSITORY>/tree/main/pcb)
```

If your PCB files aren't in a `pcb` folder on the `main` branch, change the end of the link to match.

It shows up like this:

[![View PCB on KiCanvas](https://hack.club/pcb-badge)](https://kicanvas.org/?repo=https://github.com/hackclub/orpheus-pico)


## 5. Ship it!

Open your project on Crossroads and fill in every required field.

If you're journaling in a JOURNAL.md, make sure its up to date and in your repo before shipping.

For the demo link, use your public Onshape link if you have a CAD design there. If not, use the link to a 3D viewer (for other CAD-only projects), KiCanvas (for PCB projects), whatever shows your project best! If none of these fit, you can use your repository URL

.....and click ship!

---

This page was taken from Hack Club's [hardware codex](https://codex.hackclub.com). Adapted for #crossroads by @alex (L variant), reach out on Slack if you have suggestions/concerns/remarks :)
