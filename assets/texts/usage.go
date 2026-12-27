// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package texts

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Unused keys: a key of the interface or of the voice is used when the code an app ships names it, outside its
// tests and what is generated. Here alone is decided which key is unused, for every app, reading the
// repository: no app decides it on its own.
//
//   - Apple (apple/: the Mac, iOS, the watch and the widgets are one app): the accessor, L10n.<SwiftName> for an
//     interface key (or <SwiftName> alone inside an extension L10n { … }, which ends at the first "}" of its
//     column) and Spoken.<SpokenSwiftName> for a phrase of the voice. The keys of the system area are used: the
//     generator writes them into the apps' Info.plist. So is a key with x-loc-key: iOS looks it up by its name,
//     the loc-key of an APNs alert that the push relay sends.
//   - Android (android/app and android/core, their src/main): R.string.<key>, R.plurals.<key>, @string/<key> or
//     @plurals/<key>; a phrase of the voice by its key in a string literal.
//   - The desktop (desktop/packages and desktop/app): the key in a string literal, in t(…), in spokenText(…) or
//     in a literal map of keys.
//
// There are no patterns nor prefixes: a key built from pieces is not named, so a compound key is written whole,
// in a literal map. A key common to every platform is unused when no app uses it. A key with x-platforms is
// unused when one of the apps it names does not use it: x-platforms then lies. The engine's codes are not
// keys of the catalog, and the rule does not read them.

// App is an app the rule reads the code of: a target, and the folders of the repository its shipped code is in.
type usageApp struct {
	id    string
	roots []string
	// file tells whether a file is shipped code the rule reads, by its path relative to the repository.
	file func(rel string) bool
	// skipDir tells whether a folder holds no shipped code (tests, generated code, other people's code).
	skipDir func(rel, name string) bool
	// scan collects the names a file's code uses.
	scan func(data []byte, names map[string]bool)
	// names are the names that use a key, of which one is enough.
	names func(e *Entry) []string
	// how says how the app names a key, for the message.
	how func(e *Entry) string
}

var (
	appleUse = regexp.MustCompile("\\b(L10n|Spoken)\\s*\\.\\s*`?([A-Za-z_][A-Za-z0-9_]*)")
	// appleExtension is the start of an extension of L10n, at the start of a line, and appleIdent a name inside
	// it.
	appleExtension = regexp.MustCompile(`(?m)^extension\s+L10n\b[^\n]*$`)
	appleIdent     = regexp.MustCompile("\\b[a-z][A-Za-z0-9_]*\\b")
	// androidUse is a resource of a text: R.string.key in Kotlin or Java, @string/key in XML.
	androidUse = regexp.MustCompile(`(?:\bR\s*\.\s*(?:string|plurals)\s*\.\s*|@(?:string|plurals)/)([a-z][a-z0-9_]*)`)
	// keyLiteral is a string literal that could be a key.
	keyLiteral = regexp.MustCompile("[\"'`]([a-z][a-z0-9_]*)[\"'`]")
)

func hasAnyDir(rel string, names ...string) bool {
	for _, part := range strings.Split(rel, "/") {
		for _, n := range names {
			if part == n {
				return true
			}
		}
	}
	return false
}

var usageApps = []usageApp{
	{
		id:    "apple",
		roots: []string{AppDir},
		file: func(rel string) bool {
			return strings.HasSuffix(rel, ".swift") && !strings.HasSuffix(rel, "Tests.swift")
		},
		skipDir: func(rel, name string) bool {
			// The tests (macOSTests, iOSTests…), the generated accessors and the scripts and other people's code,
			// which no app ships.
			return strings.HasSuffix(name, "Tests") || name == "Generated" ||
				rel == AppDir+"/scripts" || rel == AppDir+"/third_party" || rel == AppDir+"/docs"
		},
		scan: func(data []byte, names map[string]bool) {
			for _, m := range appleUse.FindAllSubmatch(data, -1) {
				names[string(m[1])+"."+string(m[2])] = true
			}
			for _, loc := range appleExtension.FindAllIndex(data, -1) {
				body := data[loc[1]:]
				if end := bytes.Index(body, []byte("\n}")); end >= 0 {
					body = body[:end]
				}
				for _, id := range appleIdent.FindAll(body, -1) {
					names["L10n."+string(id)] = true
				}
			}
		},
		names: func(e *Entry) []string {
			if e.Area == SpokenArea {
				return []string{"Spoken." + SpokenSwiftName(e.Key)}
			}
			return []string{"L10n." + SwiftName(e.Key)}
		},
		how: func(e *Entry) string {
			if e.Area == SpokenArea {
				return "Spoken." + SpokenSwiftName(e.Key)
			}
			return "L10n." + SwiftName(e.Key)
		},
	},
	{
		id:    "android",
		roots: []string{AndroidDirName + "/app", AndroidDirName + "/core"},
		file: func(rel string) bool {
			if !strings.Contains(rel, "/src/main/") {
				return false
			}
			switch filepath.Ext(rel) {
			case ".kt", ".java", ".xml":
				return true
			}
			return false
		},
		skipDir: func(rel, name string) bool { return name == "build" },
		scan: func(data []byte, names map[string]bool) {
			for _, m := range androidUse.FindAllSubmatch(data, -1) {
				names["R."+string(m[1])] = true
			}
			for _, m := range keyLiteral.FindAllSubmatch(data, -1) {
				if strings.HasPrefix(string(m[1]), SpokenKeyPrefix) {
					names[`"`+string(m[1])+`"`] = true
				}
			}
		},
		names: func(e *Entry) []string {
			if e.Area == SpokenArea {
				return []string{`"` + e.Key + `"`}
			}
			return []string{"R." + e.Key}
		},
		how: func(e *Entry) string {
			if e.Area == SpokenArea {
				return `"` + e.Key + `"`
			}
			return "R.string." + e.Key + ", @string/" + e.Key
		},
	},
	{
		id:    "desktop",
		roots: []string{DesktopPackagesDir, "desktop/app"},
		file: func(rel string) bool {
			if !strings.HasSuffix(rel, ".ts") && !strings.HasSuffix(rel, ".tsx") {
				return false
			}
			base := filepath.Base(rel)
			return !strings.HasSuffix(base, ".d.ts") && !strings.Contains(base, ".test.") && !strings.Contains(base, ".spec.")
		},
		skipDir: func(rel, name string) bool {
			// The tests (test/, real/, the fakes of testing/ and its package), the generated keys and the
			// harness of the screenshots (app/screens), which the app does not ship.
			switch name {
			case "node_modules", "dist", "generated", "test", "tests", "__tests__", "testing", "testFixtures", "real":
				return true
			}
			return rel == "desktop/app/screens"
		},
		scan: func(data []byte, names map[string]bool) {
			for _, m := range keyLiteral.FindAllSubmatch(data, -1) {
				names[`"`+string(m[1])+`"`] = true
			}
		},
		names: func(e *Entry) []string { return []string{`"` + e.Key + `"`} },
		how:   func(e *Entry) string { return `"` + e.Key + `"` },
	},
}

// Uses are the names each app's shipped code uses, by app (a target's id).
type Uses map[string]map[string]bool

// CollectUses reads the shipped code of every app of the repository. An app whose folders are not there uses
// nothing.
func CollectUses(repo string) (Uses, error) {
	uses := Uses{}
	for _, app := range usageApps {
		names := map[string]bool{}
		for _, root := range app.roots {
			dir := filepath.Join(repo, filepath.FromSlash(root))
			if _, err := os.Stat(dir); os.IsNotExist(err) {
				continue
			}
			err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return err
				}
				rel, _ := filepath.Rel(repo, path)
				rel = filepath.ToSlash(rel)
				if d.IsDir() {
					if path != dir && (strings.HasPrefix(d.Name(), ".") || app.skipDir(rel, d.Name())) {
						return filepath.SkipDir
					}
					return nil
				}
				if !d.Type().IsRegular() || !app.file(rel) {
					return nil
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				app.scan(data, names)
				return nil
			})
			if err != nil {
				return nil, fmt.Errorf("texts: reading the code of %s: %w", root, err)
			}
		}
		uses[app.id] = names
	}
	return uses, nil
}

// Uses tells whether an app uses a key. The keys of the system area are the Apple apps' Info.plist, which
// the generator writes, and iOS looks a key with x-loc-key up by its name: for Apple they are used.
func (u Uses) Uses(appID string, e *Entry) bool {
	if appID == "apple" && (e.Area == "system" || e.LocKey != "") {
		return true
	}
	for _, app := range usageApps {
		if app.id != appID {
			continue
		}
		for _, n := range app.names(e) {
			if u[appID][n] {
				return true
			}
		}
	}
	return false
}

// appsOf are the apps a key reaches: every app for a common key, those of its x-platforms otherwise.
func appsOf(e *Entry) []string {
	var out []string
	for _, t := range targets {
		for _, p := range t.Platforms {
			if e.For(p) {
				out = append(out, t.ID)
				break
			}
		}
	}
	return out
}

func usageHow(appID string, e *Entry) string {
	for _, app := range usageApps {
		if app.id == appID {
			return app.how(e)
		}
	}
	return ""
}

func usageRoots(appID string) string {
	for _, app := range usageApps {
		if app.id == appID {
			return strings.Join(app.roots, ", ")
		}
	}
	return ""
}

// CheckUses lists the unused keys of the catalog, interface and voice: a common key no app uses, and a key
// with x-platforms that one of its apps does not use, naming that app. With a target it judges only that app:
// a common key no app uses, and a key with x-platforms naming the target's platforms that the target does not
// use.
func CheckUses(cat *Catalog, uses Uses, target string) Problems {
	var probs Problems
	for _, e := range cat.AllEntries() {
		apps := appsOf(e)
		file := FileName(e.Area, Template)
		if e.Platforms == nil {
			used := false
			for _, a := range apps {
				if uses.Uses(a, e) {
					used = true
					break
				}
			}
			if used || (target != "" && !contains(apps, target)) {
				continue
			}
			var hows []string
			for _, a := range apps {
				hows = append(hows, a+" ("+usageHow(a, e)+")")
			}
			probs = append(probs, Problem{File: file, Key: e.Key, Msg: fmt.Sprintf(
				"unused: no app names it (%s), outside tests and generated code: remove it from the catalog, in every language",
				strings.Join(hows, ", "))})
			continue
		}
		for _, a := range apps {
			if (target != "" && a != target) || uses.Uses(a, e) {
				continue
			}
			probs = append(probs, Problem{File: file, Key: e.Key, Msg: fmt.Sprintf(
				"unused by %s: x-platforms names %s, but no shipped code of %s names it (%s): use it there, or take %s out of x-platforms",
				a, strings.Join(platformsOf(e, a), ", "), usageRoots(a), usageHow(a, e), strings.Join(platformsOf(e, a), ", "))})
		}
	}
	return probs
}

// platformsOf are the platforms of a key's x-platforms that an app serves.
func platformsOf(e *Entry, appID string) []string {
	t, _ := LookupTarget(appID)
	var out []string
	for _, p := range e.Platforms {
		if contains(t.Platforms, p) {
			out = append(out, p)
		}
	}
	return out
}

// CheckRepoUses reads the repository's code and lists the unused keys of its catalog (CheckUses).
func CheckRepoUses(repo string, cat *Catalog, target string) (Problems, error) {
	uses, err := CollectUses(repo)
	if err != nil {
		return nil, err
	}
	return CheckUses(cat, uses, target), nil
}
