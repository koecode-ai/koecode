// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package mobileapps validates store listings and official badges for «Link your phone».
package mobileapps

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Languages are the apps' languages, the ones every listing and badge is given in.
var Languages = []string{"en", "es"}

// StoreOrder is the order of the badges: the App Store's first, as Apple asks when it stands beside other
// platforms' badges.
var StoreOrder = []string{"app_store", "google_play"}

// storeRules is what each store's listings and badges must say.
var storeRules = map[string]struct {
	host string
	// name is the store's name, which its badge's text always carries untranslated.
	name string
	// listing checks a listing's URL in a language and returns the app's id in that store.
	listing func(u *url.URL, lang string) (string, error)
}{
	"app_store":   {host: "apps.apple.com", name: "App Store", listing: appStoreListing},
	"google_play": {host: "play.google.com", name: "Google Play", listing: googlePlayListing},
}

// appStoreStorefront is the App Store's storefront of each language.
var appStoreStorefront = map[string]string{"en": "us", "es": "es"}

var appStorePath = regexp.MustCompile(`^/([a-z]{2})/app/id([0-9]+)$`)

func appStoreListing(u *url.URL, lang string) (string, error) {
	m := appStorePath.FindStringSubmatch(u.Path)
	if m == nil || u.RawQuery != "" {
		return "", errors.New("is not https://apps.apple.com/<storefront>/app/id<number>")
	}
	if m[1] != appStoreStorefront[lang] {
		return "", fmt.Errorf("is the storefront %q, not %q", m[1], appStoreStorefront[lang])
	}
	return m[2], nil
}

func googlePlayListing(u *url.URL, lang string) (string, error) {
	q := u.Query()
	if u.Path != "/store/apps/details" || len(q) != 2 || q.Get("id") == "" {
		return "", errors.New("is not https://play.google.com/store/apps/details?id=<package>&hl=<language>")
	}
	if q.Get("hl") != lang {
		return "", fmt.Errorf("has hl=%q, not %q", q.Get("hl"), lang)
	}
	return q.Get("id"), nil
}

// Badge is one store's official badge in one language.
type Badge struct {
	// File is the SVG, relative to the source folder (badges/…).
	File string `json:"file"`
	// Text is what the badge says, the accessible name of its link.
	Text string `json:"text"`
	// Width and Height are the SVG's viewBox: the apps draw it at a height and keep this ratio.
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	// SHA256 is the file's digest as the store published it: the file is never modified.
	SHA256 string `json:"sha256"`
	// Source is where the file was downloaded from (https), and Retrieved the day, YYYY-MM-DD.
	Source    string `json:"source"`
	Retrieved string `json:"retrieved"`
}

// Store is a store of the mobile app: its listing and badge in each language.
type Store struct {
	ID      string            `json:"id"`
	Listing map[string]string `json:"listing"`
	Badge   map[string]Badge  `json:"badge"`
}

// Stores is stores.json.
type Stores struct {
	Stores []Store `json:"stores"`
}

var (
	viewBox    = regexp.MustCompile(`<svg\b[^>]*\bviewBox="([^"]*)"`)
	shaPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)
)

// Source is the validated source.
type Source struct {
	Stores Stores
}

// Load reads and validates the source folder. Every problem found is returned, each naming its file.
func Load(fsys fs.FS) (*Source, error) {
	var problems []error
	fail := func(file, format string, args ...any) {
		problems = append(problems, fmt.Errorf("%s: %s", file, fmt.Sprintf(format, args...)))
	}
	src := &Source{}
	if err := decode(fsys, "stores.json", &src.Stores); err != nil {
		problems = append(problems, err)
	} else {
		checkStores(fsys, src.Stores, fail)
	}
	if len(problems) > 0 {
		return nil, errors.Join(problems...)
	}
	return src, nil
}

// decode reads a JSON file strictly: an unknown field or anything after the object is an error.
func decode(fsys fs.FS, file string, into any) error {
	data, err := fs.ReadFile(fsys, file)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if dec.More() {
		return fmt.Errorf("%s: more than one JSON value", file)
	}
	return nil
}

func checkStores(fsys fs.FS, s Stores, fail func(file, format string, args ...any)) {
	const file = "stores.json"
	ids := make([]string, len(s.Stores))
	for i, store := range s.Stores {
		ids[i] = store.ID
	}
	if strings.Join(ids, ",") != strings.Join(StoreOrder, ",") {
		fail(file, "the stores are %v, not %v in that order (the App Store's badge goes first)", ids, StoreOrder)
	}
	used := map[string]bool{}
	for _, store := range s.Stores {
		rule, known := storeRules[store.ID]
		if !known {
			continue
		}
		where := file + " " + store.ID
		checkLanguages(where+" listing", keys(store.Listing), fail)
		checkLanguages(where+" badge", keys(store.Badge), fail)
		appID := ""
		for _, lang := range Languages {
			raw, ok := store.Listing[lang]
			if ok {
				u, err := url.Parse(raw)
				switch {
				case err != nil || u.Scheme != "https" || u.Host != rule.host || u.User != nil || u.Fragment != "":
					fail(where, "the listing in %s, %q, is not an https URL on %s", lang, raw, rule.host)
				default:
					id, err := rule.listing(u, lang)
					if err != nil {
						fail(where, "the listing in %s, %q, %v", lang, raw, err)
					} else if appID != "" && id != appID {
						fail(where, "the listing in %s names the app %q, another than %q", lang, id, appID)
					} else {
						appID = id
					}
				}
			}
			badge, ok := store.Badge[lang]
			if !ok {
				continue
			}
			if !strings.Contains(badge.Text, rule.name) {
				fail(where, "the badge's text in %s, %q, does not say %q (a store's name is never translated)", lang, badge.Text, rule.name)
			}
			if used[badge.File] {
				fail(where, "the badge file %s is used twice", badge.File)
			}
			used[badge.File] = true
			checkBadge(fsys, where+" "+lang, badge, fail)
		}
	}
	// Every badge in the folder is one of the source's: none lies there unused.
	files, err := fs.ReadDir(fsys, "badges")
	if err != nil {
		fail("badges", "%v", err)
		return
	}
	for _, f := range files {
		if !used["badges/"+f.Name()] {
			fail("badges/"+f.Name(), "is no store's badge in stores.json")
		}
	}
}

func checkBadge(fsys fs.FS, where string, b Badge, fail func(file, format string, args ...any)) {
	if !strings.HasPrefix(b.File, "badges/") || !strings.HasSuffix(b.File, ".svg") || strings.Contains(b.File[len("badges/"):], "/") {
		fail(where, "the badge %q is not an SVG in badges/", b.File)
		return
	}
	if strings.TrimSpace(b.Text) == "" {
		fail(where, "the badge has no text")
	}
	if u, err := url.Parse(b.Source); err != nil || u.Scheme != "https" || u.Host == "" {
		fail(where, "the badge's source %q is not an https URL", b.Source)
	}
	if _, err := time.Parse(time.DateOnly, b.Retrieved); err != nil {
		fail(where, "the badge's retrieved %q is not YYYY-MM-DD", b.Retrieved)
	}
	data, err := fs.ReadFile(fsys, b.File)
	if err != nil {
		fail(where, "%v", err)
		return
	}
	if !shaPattern.MatchString(b.SHA256) {
		fail(where, "the badge's sha256 %q is not 64 lower-case hex digits", b.SHA256)
	}
	sum := sha256.Sum256(data)
	if got := hex.EncodeToString(sum[:]); got != b.SHA256 {
		fail(b.File, "its SHA-256 is %s, not the published file's %s: the official badges are never modified", got, b.SHA256)
	}
	m := viewBox.FindSubmatch(data)
	if m == nil {
		fail(b.File, "has no viewBox")
		return
	}
	box := strings.Fields(string(m[1]))
	if len(box) != 4 {
		fail(b.File, "has the viewBox %q", m[1])
		return
	}
	w, errW := strconv.ParseFloat(box[2], 64)
	h, errH := strconv.ParseFloat(box[3], 64)
	if errW != nil || errH != nil || w != b.Width || h != b.Height {
		fail(where, "the badge's size %g × %g is not its viewBox's %s × %s", b.Width, b.Height, box[2], box[3])
	}
}

func checkLanguages(where string, got []string, fail func(file, format string, args ...any)) {
	if strings.Join(got, ",") != strings.Join(sorted(Languages), ",") {
		fail(where, "has the languages %v, not %v", got, Languages)
	}
}

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func sorted(in []string) []string {
	out := append([]string(nil), in...)
	sort.Strings(out)
	return out
}
