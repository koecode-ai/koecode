// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package agenticons

import (
	"fmt"
	"strings"
)

// Where each platform's resources go, relative to the root of the repository. The generator owns these places:
// it deletes there whatever it did not generate, so an icon removed from the source disappears everywhere.
const (
	// AppleDir is a folder of the asset catalog apple/Shared/Assets.xcassets, a synchronized folder of the Xcode
	// project, so adding image sets never changes project.pbxproj. Its Contents.json gives it a namespace: the
	// apps look an icon up as "AgentIcons/<id>".
	AppleDir = "apple/Shared/Assets.xcassets/AgentIcons"
	// AndroidRes holds drawable/agent_icon_<name>.xml and drawable-night/agent_icon_<name>.xml.
	AndroidRes = "android/app/src/main/res"
	// AndroidTable is the generated Kotlin table from catalog id to drawable, so the app needs no lookup by name.
	AndroidTable = "android/app/src/main/kotlin/ai/koecode/android/feature/sessions/AgentIconResources.kt"
	// DesktopDir holds <id>.light.svg and <id>.dark.svg, which the desktop app loads with import.meta.glob.
	DesktopDir = "desktop/packages/sessions/assets/agents"
)

// regenerate is the command that rewrites the generated resources, for the messages.
const regenerate = "go -C assets/agents run ./cmd/generate"

// Output is what the generator writes for one platform: file contents by slash-separated path from the root of
// the repository, and the id each file belongs to.
type Output struct {
	Platform Platform
	Files    map[string][]byte
	IDs      map[string]string
}

func newOutput(p Platform) *Output {
	return &Output{Platform: p, Files: map[string][]byte{}, IDs: map[string]string{}}
}

func (o *Output) add(path, id string, data []byte) {
	o.Files[path] = data
	o.IDs[path] = id
}

// Generate returns the resources of one platform. The output depends only on the source: ids sorted, numbers in
// their shortest exact form, no dates, a fixed key order and a final newline.
func Generate(s *Source, p Platform) (*Output, error) {
	switch p {
	case Apple:
		return generateApple(s), nil
	case Android:
		return generateAndroid(s), nil
	case Desktop:
		return generateDesktop(s), nil
	}
	return nil, fmt.Errorf("unknown platform %q", p)
}

// --- SVG (Apple and desktop) ------------------------------------------------------------------------------------

// svgVariant writes one variant of an icon as a standalone SVG of the common format.
func svgVariant(icon *Icon, v variant) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "<svg xmlns=%q width=\"%d\" height=\"%d\" viewBox=\"0 0 %d %d\">\n", svgNamespace, Canvas, Canvas, Canvas, Canvas)
	used := map[string]bool{v.tile.gradient: true}
	for _, s := range v.shapes {
		used[s.fill.gradient] = true
	}
	var defs strings.Builder
	for _, g := range icon.gradients {
		if !used[g.id] {
			continue
		}
		if g.radial {
			fmt.Fprintf(&defs, "<radialGradient id=%q cx=\"%s\" cy=\"%s\" r=\"%s\" gradientUnits=\"userSpaceOnUse\">\n", g.id, num(g.cx), num(g.cy), num(g.r))
		} else {
			fmt.Fprintf(&defs, "<linearGradient id=%q x1=\"%s\" y1=\"%s\" x2=\"%s\" y2=\"%s\" gradientUnits=\"userSpaceOnUse\">\n", g.id, num(g.x1), num(g.y1), num(g.x2), num(g.y2))
		}
		for _, st := range g.stops {
			fmt.Fprintf(&defs, "<stop offset=\"%s\" stop-color=\"%s\"", num(st.offset), st.color)
			if st.opacity != 1 {
				fmt.Fprintf(&defs, " stop-opacity=\"%s\"", num(st.opacity))
			}
			defs.WriteString("/>\n")
		}
		if g.radial {
			defs.WriteString("</radialGradient>\n")
		} else {
			defs.WriteString("</linearGradient>\n")
		}
	}
	if defs.Len() > 0 {
		b.WriteString("<defs>\n" + defs.String() + "</defs>\n")
	}
	fmt.Fprintf(&b, "<rect width=\"%d\" height=\"%d\" rx=\"%d\" fill=\"%s\"/>\n", Canvas, Canvas, TileRadius, svgPaint(v.tile))
	for _, s := range v.shapes {
		fmt.Fprintf(&b, "<path d=\"%s\" fill=\"%s\"", s.path, svgPaint(s.fill))
		if s.evenOdd {
			b.WriteString(` fill-rule="evenodd"`)
		}
		if s.opacity != 1 {
			fmt.Fprintf(&b, " fill-opacity=\"%s\"", num(s.opacity))
		}
		b.WriteString("/>\n")
	}
	b.WriteString("</svg>\n")
	return []byte(b.String())
}

func svgPaint(p paint) string {
	if p.gradient != "" {
		return "url(#" + p.gradient + ")"
	}
	return p.color
}

// --- Apple ------------------------------------------------------------------------------------------------------

// The asset catalog's own JSON layout (Xcode's spacing and key order), so opening the catalog in Xcode does not
// rewrite the generated files.
const appleFolderContents = `{
  "info" : {
    "author" : "xcode",
    "version" : 1
  },
  "properties" : {
    "provides-namespace" : true
  }
}
`

const appleImageSetContents = `{
  "images" : [
    {
      "filename" : "%[1]s.light.svg",
      "idiom" : "universal"
    },
    {
      "appearances" : [
        {
          "appearance" : "luminosity",
          "value" : "dark"
        }
      ],
      "filename" : "%[1]s.dark.svg",
      "idiom" : "universal"
    }
  ],
  "info" : {
    "author" : "xcode",
    "version" : 1
  },
  "properties" : {
    "preserves-vector-representation" : true,
    "template-rendering-intent" : "original"
  }
}
`

func generateApple(s *Source) *Output {
	o := newOutput(Apple)
	o.add(AppleDir+"/Contents.json", "", []byte(appleFolderContents))
	for _, id := range s.IDs() {
		icon := s.icons[id]
		dir := AppleDir + "/" + id + ".imageset"
		o.add(dir+"/Contents.json", id, []byte(fmt.Sprintf(appleImageSetContents, id)))
		o.add(dir+"/"+id+".light.svg", id, svgVariant(icon, icon.light))
		o.add(dir+"/"+id+".dark.svg", id, svgVariant(icon, icon.dark))
	}
	return o
}

// --- Desktop ----------------------------------------------------------------------------------------------------

func generateDesktop(s *Source) *Output {
	o := newOutput(Desktop)
	for _, id := range s.IDs() {
		icon := s.icons[id]
		o.add(DesktopDir+"/"+id+".light.svg", id, svgVariant(icon, icon.light))
		o.add(DesktopDir+"/"+id+".dark.svg", id, svgVariant(icon, icon.dark))
	}
	return o
}

// --- Android ----------------------------------------------------------------------------------------------------

// androidColor turns #rrggbb and an opacity into Android's #AARRGGBB.
func androidColor(c string, opacity float64) string {
	a := int(opacity*255 + 0.5)
	return fmt.Sprintf("#%02X%s", a, strings.ToUpper(c[1:]))
}

// vectorDrawable writes one variant as a VectorDrawable. The tile is a path with the tile's outline; gradients are
// inline aapt:attr gradients, which the app's minimum API level draws.
func vectorDrawable(icon *Icon, v variant) []byte {
	gradients := map[string]gradient{}
	for _, g := range icon.gradients {
		gradients[g.id] = g
	}
	var b strings.Builder
	b.WriteString("<?xml version=\"1.0\" encoding=\"utf-8\"?>\n")
	fmt.Fprintf(&b, "<!-- Generated from assets/agents/icons/%s.svg: do not edit. Regenerate with `%s`. -->\n", icon.ID, regenerate)
	b.WriteString("<vector xmlns:android=\"http://schemas.android.com/apk/res/android\"\n")
	b.WriteString("    xmlns:aapt=\"http://schemas.android.com/aapt\"\n")
	fmt.Fprintf(&b, "    android:width=\"%ddp\"\n    android:height=\"%ddp\"\n", Canvas, Canvas)
	fmt.Fprintf(&b, "    android:viewportWidth=\"%d\"\n    android:viewportHeight=\"%d\">\n", Canvas, Canvas)
	writePath := func(data string, p paint, opacity float64, evenOdd bool) {
		fmt.Fprintf(&b, "    <path\n        android:pathData=\"%s\"", data)
		if evenOdd {
			b.WriteString("\n        android:fillType=\"evenOdd\"")
		}
		if opacity != 1 {
			fmt.Fprintf(&b, "\n        android:fillAlpha=\"%s\"", num(opacity))
		}
		if p.gradient == "" {
			fmt.Fprintf(&b, "\n        android:fillColor=\"%s\"/>\n", androidColor(p.color, 1))
			return
		}
		g := gradients[p.gradient]
		b.WriteString(">\n        <aapt:attr name=\"android:fillColor\">\n")
		if g.radial {
			fmt.Fprintf(&b, "            <gradient\n                android:type=\"radial\"\n                android:centerX=\"%s\"\n                android:centerY=\"%s\"\n                android:gradientRadius=\"%s\">\n", num(g.cx), num(g.cy), num(g.r))
		} else {
			fmt.Fprintf(&b, "            <gradient\n                android:type=\"linear\"\n                android:startX=\"%s\"\n                android:startY=\"%s\"\n                android:endX=\"%s\"\n                android:endY=\"%s\">\n", num(g.x1), num(g.y1), num(g.x2), num(g.y2))
		}
		for _, st := range g.stops {
			fmt.Fprintf(&b, "                <item android:offset=\"%s\" android:color=\"%s\"/>\n", num(st.offset), androidColor(st.color, st.opacity))
		}
		b.WriteString("            </gradient>\n        </aapt:attr>\n    </path>\n")
	}
	writePath(tilePathData(), v.tile, 1, false)
	for _, s := range v.shapes {
		writePath(s.path.String(), s.fill, s.opacity, s.evenOdd)
	}
	b.WriteString("</vector>\n")
	return []byte(b.String())
}

func generateAndroid(s *Source) *Output {
	o := newOutput(Android)
	var table strings.Builder
	for _, id := range s.IDs() {
		icon := s.icons[id]
		name := AndroidResourceName(id)
		o.add(AndroidRes+"/drawable/"+name+".xml", id, vectorDrawable(icon, icon.light))
		o.add(AndroidRes+"/drawable-night/"+name+".xml", id, vectorDrawable(icon, icon.dark))
		if id != GenericID {
			fmt.Fprintf(&table, "        %q to R.drawable.%s,\n", id, name)
		}
	}
	kt := `// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright © 2026 Think Big Labs S.L.

// Generated from assets/agents/icons: do not edit. Regenerate with ` + "`" + regenerate + "`" + `.

package ai.koecode.android.feature.sessions

import ai.koecode.android.R
import androidx.annotation.DrawableRes

/** The drawable of every agent icon of the common source, by catalog id. Dark variants are in drawable-night. */
internal object AgentIconResources {
    /** The generic icon: the one of every id without an icon of its own. */
    @DrawableRes
    val generic: Int = R.drawable.` + AndroidResourceName(GenericID) + `

    /** The ids with an icon of their own. */
    val byId: Map<String, Int> = mapOf(
` + table.String() + `    )

    /** The drawable of [id]: its own icon, else the generic one. */
    @DrawableRes
    fun of(id: String?): Int = id?.let(byId::get) ?: generic
}
`
	o.add(AndroidTable, "", []byte(kt))
	return o
}
