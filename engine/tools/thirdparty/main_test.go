// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClassify(t *testing.T) {
	const bsdHead = `Copyright (c) 2009 The Go Authors. All rights reserved.

Redistribution and use in source and binary forms, with or without
modification, are permitted provided that the following conditions are
met:

   * Redistributions of source code must retain the above copyright
notice, this list of conditions and the following disclaimer.
   * Redistributions in binary form must reproduce the above
copyright notice, this list of conditions and the following disclaimer
in the documentation and/or other materials provided with the
distribution.
`
	const bsdThird = `   * Neither the name of Google Inc. nor the names of its
contributors may be used to endorse or promote products derived from
this software without specific prior written permission.
`
	const bsdAdvertising = `   * All advertising materials mentioning features or use of this software
must display the following acknowledgement.
`
	cases := []struct {
		name, text, want string
	}{
		{"mit", `MIT License

Copyright (c) 2026 Someone

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction.

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.`, "MIT"},
		{"isc", `Copyright (c) 2025 Coder

Permission to use, copy, modify, and distribute this software for any
purpose with or without fee is hereby granted, provided that the above
copyright notice and this permission notice appear in all copies.`, "ISC"},
		{"isc and/or", `Permission to use, copy, modify, and/or distribute this software for any
purpose with or without fee is hereby granted.`, "ISC"},
		{"bsd-2", bsdHead, "BSD-2-Clause"},
		{"bsd-3", bsdHead + bsdThird, "BSD-3-Clause"},
		{"bsd-4", bsdHead + bsdAdvertising + bsdThird, ""},
		{"apache", `                                 Apache License
                           Version 2.0, January 2004
                        http://www.apache.org/licenses/

   TERMS AND CONDITIONS FOR USE, REPRODUCTION, AND DISTRIBUTION`, "Apache-2.0"},
		{"gpl quoting mit", `GNU GENERAL PUBLIC LICENSE Version 2.
Permission is hereby granted, free of charge, to any person obtaining a copy.
The above copyright notice and this permission notice shall be included.`, ""},
		{"mpl", "Mozilla Public License Version 2.0", ""},
		{"unknown", "All rights reserved. Do not copy.", ""},
	}
	for _, c := range cases {
		if got := classify(c.text); got != c.want {
			t.Errorf("%s: classify = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestLicenceFile(t *testing.T) {
	for name, want := range map[string]bool{
		"LICENSE": true, "LICENSE.txt": true, "License.md": true, "LICENCE": true,
		"COPYING": true, "NOTICE": true, "PATENTS": true, "LICENSE-APACHE": true,
		"README.md": false, "licenses.go": false, "go.mod": false,
	} {
		if got := licenceFile.MatchString(name); got != want {
			t.Errorf("licenceFile(%q) = %v, want %v", name, got, want)
		}
	}
}

// A module of the repository without a licence of its own is the
// repository's code (no entry); one with its own licence, or one outside
// the repository, is listed.
func TestOwnCode(t *testing.T) {
	repo := t.TempDir()
	mkdir := func(rel string, files ...string) string {
		dir := filepath.Join(repo, rel)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return dir
	}
	cases := []struct {
		dir  string
		want bool
	}{
		{mkdir("assets/guide", "go.mod", "README.md"), true},
		{mkdir("assets/signed", "go.mod", "LICENSE"), false},
		{mkdir("assets/copying", "go.mod", "COPYING.txt"), false},
		{filepath.Join(filepath.Dir(repo), "elsewhere"), false},
	}
	for _, c := range cases {
		got, err := ownCode(c.dir, repo)
		if err != nil {
			t.Fatalf("%s: %v", c.dir, err)
		}
		if got != c.want {
			t.Errorf("ownCode(%s) = %v, want %v", c.dir, got, c.want)
		}
	}
}
