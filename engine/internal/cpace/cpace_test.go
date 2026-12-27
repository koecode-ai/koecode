// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package cpace

import (
	"bytes"
	"crypto/sha512"
	"encoding/hex"
	"testing"

	"filippo.io/edwards25519/field"
)

// The test vectors of draft-irtf-cfrg-cpace-21, copied from its appendices
// A.1 and B.1 (CPACE-X25519-SHA512). vectors_test.go writes the B.1 part
// into the shared file too.
var draft = struct {
	prs, ci, sid, ada, adb               string
	generatorString, hashGeneratorString string
	decodedFieldElement, generator       string
	ya, shareA, yb, shareB, k, iskIR     string
}{
	prs: "50617373776f7264",
	ci:  "0b415f696e69746961746f720b425f726573706f6e646572",
	sid: "7e4b4791d6a8ef019b936c79fb7f2c57",
	ada: "414461",
	adb: "414462",
	generatorString: "0843506163653235350850617373776f72646d000000000000000000" +
		"00000000000000000000000000000000000000000000000000000000" +
		"00000000000000000000000000000000000000000000000000000000" +
		"00000000000000000000000000000000000000000000000000000000" +
		"00000000000000000000000000000000180b415f696e69746961746f" +
		"720b425f726573706f6e646572107e4b4791d6a8ef019b936c79fb7f" +
		"2c57",
	hashGeneratorString: "03998087bdb1a2617bbe25ef5a7c18cd4f84f902328701790958755ee4aed1d3",
	decodedFieldElement: "03998087bdb1a2617bbe25ef5a7c18cd4f84f902328701790958755ee4aed153",
	generator:           "d04bf6d41f6a289632a2e929fa29bebd51092512a7829fdde7d314b62f05a73f",
	ya:                  "21b4f4bd9e64ed355c3eb676a28ebedaf6d8f17bdc365995b319097153044080",
	shareA:              "1d13c89278cdadd826f6d8d7f887701430f8380ddc17611cdd6dc989ce0c9f32",
	yb:                  "848b0779ff415f0af4ea14df9dd1d3c29ac41d836c7808896c4eba19c51ac40a",
	shareB:              "248cccf6d5cdc3646f0ad593f9e6cef4e69d4945f8372e623512ecea32185623",
	k:                   "5b067effbdc0b2a0e1d907b21ebb25cfedb96a852179a847c37e43ee71322c6b",
	iskIR: "6e19b875f7a561d6b3ca3dbb9ef42ac55de3e717881018204b8922b4" +
		"d5e53bb2aa82c300bea7b65d2b671da71922ddf6472301b79bc270ad" +
		"fa8bf413285f2263",
}

// draftLowOrder is B.1.10: scalar_mult_vfy(s, u) for the low-order points
// and their non-canonical encodings. An empty result is the neutral element,
// which aborts (u0 to u5 and u7).
var draftLowOrder = struct {
	scalar string
	cases  [][2]string
}{
	scalar: "af46e36bf0527c9d3b16154b82465edd62144c0ac1fc5a18506a2244ba449aff",
	cases: [][2]string{
		{"0000000000000000000000000000000000000000000000000000000000000000", ""},
		{"0100000000000000000000000000000000000000000000000000000000000000", ""},
		{"ecffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f", ""},
		{"e0eb7a7c3b41b8ae1656e3faf19fc46ada098deb9c32b1fd866205165f49b800", ""},
		{"5f9c95bca3508c24b1d0b1559c83ef5b04445cc4581c8e86d8224eddd09f1157", ""},
		{"edffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f", ""},
		{"daffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff", "d8e2c776bbacd510d09fd9278b7edcd25fc5ae9adfba3b6e040e8d3b71b21806"},
		{"eeffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff7f", ""},
		{"dbffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff", "c85c655ebe8be44ba9c0ffde69f2fe10194458d137f09bbff725ce58803cdb38"},
		{"d9ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff", "db64dafa9b8fdd136914e61461935fe92aa372cb056314e1231bc4ec12417456"},
		{"cdeb7a7c3b41b8ae1656e3faf19fc46ada098deb9c32b1fd866205165f49b880", "e062dcd5376d58297be2618c7498f55baa07d7e03184e8aada20bca28888bf7a"},
		{"4c9c95bca3508c24b1d0b1559c83ef5b04445cc4581c8e86d8224eddd09f11d7", "993c6ad11c4c29da9a56f7691fd0ff8d732e49de6250b6c2e80003ff4629a175"},
	},
}

func unhex(t testing.TB, s string) []byte {
	t.Helper()
	b, err := hex.DecodeString(s)
	if err != nil {
		t.Fatalf("hex %q: %v", s, err)
	}
	return b
}

func equalHex(t *testing.T, what string, got []byte, want string) {
	t.Helper()
	if hex.EncodeToString(got) != want {
		t.Errorf("%s = %x, want %s", what, got, want)
	}
}

// TestPrependLenAndLvCat is A.1.2 and A.1.4.
func TestPrependLenAndLvCat(t *testing.T) {
	r127 := make([]byte, 127)
	r128 := make([]byte, 128)
	for i := range r128 {
		r128[i] = byte(i)
		if i < 127 {
			r127[i] = byte(i)
		}
	}
	equalHex(t, "prepend_len(\"\")", prependLen(nil), "00")
	equalHex(t, "prepend_len(\"1234\")", prependLen([]byte("1234")), "0431323334")
	equalHex(t, "prepend_len(range(127))", prependLen(r127), "7f"+hex.EncodeToString(r127))
	equalHex(t, "prepend_len(range(128))", prependLen(r128), "8001"+hex.EncodeToString(r128))
	equalHex(t, "lv_cat", lvCat([]byte("1234"), []byte("5"), nil, []byte("678")), "043132333401350003363738")
}

// TestDraftGenerator is B.1.1.
func TestDraftGenerator(t *testing.T) {
	prs, ci, sid := unhex(t, draft.prs), unhex(t, draft.ci), unhex(t, draft.sid)
	gs := generatorString(dsi, prs, ci, sid, hashBlockSize)
	equalHex(t, "generator_string", gs, draft.generatorString)
	h := sha512.Sum512(gs)
	equalHex(t, "hash generator string", h[:32], draft.hashGeneratorString)
	equalHex(t, "decoded field element", decodeUCoordinate(h[:32]).Bytes(), draft.decodedFieldElement)
	equalHex(t, "generator", calculateGenerator(prs, ci, sid), draft.generator)
}

// TestDraftExchange is B.1.2 to B.1.5.
func TestDraftExchange(t *testing.T) {
	g := unhex(t, draft.generator)
	ya, yb := unhex(t, draft.ya), unhex(t, draft.yb)
	ada, adb := unhex(t, draft.ada), unhex(t, draft.adb)
	shareA, err := scalarMultVfy(ya, g)
	if err != nil {
		t.Fatal(err)
	}
	equalHex(t, "Ya", shareA, draft.shareA)
	shareB, err := scalarMultVfy(yb, g)
	if err != nil {
		t.Fatal(err)
	}
	equalHex(t, "Yb", shareB, draft.shareB)
	ka, err := scalarMultVfy(ya, shareB)
	if err != nil {
		t.Fatal(err)
	}
	kb, err := scalarMultVfy(yb, shareA)
	if err != nil {
		t.Fatal(err)
	}
	equalHex(t, "K (A)", ka, draft.k)
	equalHex(t, "K (B)", kb, draft.k)
	equalHex(t, "ISK_IR", computeISK(unhex(t, draft.sid), ka, shareA, ada, shareB, adb), draft.iskIR)
}

// TestDraftLowOrder is B.1.10: the neutral element aborts.
func TestDraftLowOrder(t *testing.T) {
	s := unhex(t, draftLowOrder.scalar)
	for i, c := range draftLowOrder.cases {
		got, err := scalarMultVfy(s, unhex(t, c[0]))
		if c[1] == "" {
			if err != ErrInvalidShare {
				t.Errorf("u%x: err = %v, want ErrInvalidShare", i, err)
			}
			if CheckShare(unhex(t, c[0])) != ErrInvalidShare {
				t.Errorf("u%x: CheckShare accepts it", i)
			}
			continue
		}
		if err != nil {
			t.Errorf("u%x: %v", i, err)
			continue
		}
		equalHex(t, "q", got, c[1])
	}
}

// TestElligator2BothBranches checks the map against its definition: the
// result is a u coordinate on Curve25519 (u³ + Au² + u is a square) and both
// branches are reached.
func TestElligator2BothBranches(t *testing.T) {
	seen := map[bool]bool{}
	for i := range 64 {
		ci := ChannelID([]byte{byte(i)}, []byte("c"))
		gs := generatorString(dsi, []byte("000000"), ci, make([]byte, SIDSize), hashBlockSize)
		h := sha512.Sum512(gs)
		r := decodeUCoordinate(h[:32])
		seen[elligator2IsFirstBranch(r)] = true
		if !onCurve(elligator2(r)) {
			t.Fatalf("case %d: the map is not on the curve", i)
		}
	}
	if !seen[true] || !seen[false] {
		t.Fatalf("branches seen: %v", seen)
	}
}

func TestChannelIDAndCheckShare(t *testing.T) {
	ci := ChannelID([]byte("s"), []byte("c"))
	if !bytes.HasPrefix(ci, append([]byte{byte(len(Protocol))}, Protocol...)) || len(ci) != 1+len(Protocol)+2*33 {
		t.Fatalf("ChannelID = %x", ci)
	}
	if bytes.Equal(ci, ChannelID([]byte("c"), []byte("s"))) {
		t.Fatal("ChannelID ignores the order of the certificates")
	}
	if CheckShare(make([]byte, 31)) != ErrInvalidShare {
		t.Fatal("CheckShare accepts 31 bytes")
	}
	if err := CheckShare(unhex(t, draft.shareA)); err != nil {
		t.Fatalf("CheckShare(Ya) = %v", err)
	}
}

// elligator2IsFirstBranch tells whether the map of r keeps v (v³ + Av² + v
// is a square) or takes −v − A.
func elligator2IsFirstBranch(r *field.Element) bool {
	one := new(field.Element).One()
	den := new(field.Element).Square(r)
	den.Add(den, den)
	den.Add(den, one)
	v := new(field.Element).Invert(den)
	v.Multiply(v, curveA)
	v.Negate(v)
	return elligator2(r).Equal(v) == 1
}

// onCurve tells whether u³ + Au² + u is a square: u is the u coordinate of
// a point of Curve25519 (and not of its twist).
func onCurve(u *field.Element) bool {
	one := new(field.Element).One()
	gx := new(field.Element).Square(u)
	gx.Add(gx, new(field.Element).Multiply(curveA, u))
	gx.Add(gx, one)
	gx.Multiply(gx, u)
	_, ok := new(field.Element).SqrtRatio(gx, one)
	return ok == 1
}
