// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

// Package plistfixture writes property lists as `defaults export` does, for
// the tests that need a fixture of the Mac app's preferences.
package plistfixture

import (
	"bytes"
	"encoding/base64"
	"encoding/xml"
)

// Entry is a key of a property list and the bytes of its <data>.
type Entry struct {
	Key   string
	Value []byte
}

// Encode is an XML property list with entries, each a <data>, in the order
// given, as `defaults export` writes them: what a fixture of the app's
// preferences is made of.
func Encode(entries ...Entry) []byte {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n<dict>\n")
	for _, e := range entries {
		b.WriteString("\t<key>")
		_ = xml.EscapeText(&b, []byte(e.Key)) // a bytes.Buffer does not fail
		b.WriteString("</key>\n\t<data>\n")
		enc := base64.StdEncoding.EncodeToString(e.Value)
		for len(enc) > 68 {
			b.WriteString("\t" + enc[:68] + "\n")
			enc = enc[68:]
		}
		if enc != "" {
			b.WriteString("\t" + enc + "\n")
		}
		b.WriteString("\t</data>\n")
	}
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes()
}
