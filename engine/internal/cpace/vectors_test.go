// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package cpace

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"flag"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// update rewrites the shared vectors: go test ./internal/cpace -run
// TestSharedVectors -update
var update = flag.Bool("update", false, "rewrite ../protocol/schema/koewire/vectors/pairing-pin.json")

// vectorsPath is the shared file, read by the Swift and Kotlin clients too.
var vectorsPath = filepath.Join("..", "..", "..", "protocol", "schema", "koewire", "vectors", "pairing-pin.json")

// The format of the shared file. Field names are a contract with the
// clients. Binary values are lowercase hex.
type vectorFile struct {
	Description    string            `json:"description"`
	Protocol       string            `json:"protocol"`
	CPace          string            `json:"cpace"`
	Draft          draftVectors      `json:"draft"`
	LowOrderShares []string          `json:"low_order_shares"`
	ScalarMultVfy  scalarMultVectors `json:"scalar_mult_vfy"`
	Generators     []generatorVector `json:"generators"`
	Exchanges      []exchangeVector  `json:"exchanges"`
}

type draftVectors struct {
	PRS                 string `json:"prs"`
	CI                  string `json:"ci"`
	SID                 string `json:"sid"`
	ADa                 string `json:"ada"`
	ADb                 string `json:"adb"`
	GeneratorString     string `json:"generator_string"`
	HashGeneratorString string `json:"hash_generator_string"`
	DecodedFieldElement string `json:"decoded_field_element"`
	Generator           string `json:"generator"`
	Ya                  string `json:"ya"`
	ShareA              string `json:"share_a"`
	Yb                  string `json:"yb"`
	ShareB              string `json:"share_b"`
	K                   string `json:"k"`
	ISKIR               string `json:"isk_ir"`
}

type scalarMultVectors struct {
	Scalar string           `json:"scalar"`
	Cases  []scalarMultCase `json:"cases"`
}

type scalarMultCase struct {
	U string `json:"u"`
	// Result is empty for the neutral element: the receiver aborts.
	Result string `json:"result"`
}

type generatorVector struct {
	PRS       string `json:"prs"`
	CI        string `json:"ci"`
	SID       string `json:"sid"`
	Generator string `json:"generator"`
	// GX1IsSquare is the Elligator2 branch (RFC 9380 §6.7.1): true keeps x1.
	GX1IsSquare bool `json:"gx1_is_square"`
}

type exchangeVector struct {
	Name          string     `json:"name"`
	SID           string     `json:"sid"`
	Client        clientView `json:"client"`
	Engine        engineView `json:"engine"`
	EngineAccepts bool       `json:"engine_accepts"`
	ClientAccepts bool       `json:"client_accepts"`
}

type clientView struct {
	PIN                  string `json:"pin"`
	ServerCertificate    string `json:"server_certificate"`
	ClientCertificate    string `json:"client_certificate"`
	CI                   string `json:"ci"`
	Generator            string `json:"generator"`
	Ya                   string `json:"ya"`
	Share                string `json:"share"`
	K                    string `json:"k"`
	ISK                  string `json:"isk"`
	MACKey               string `json:"mac_key"`
	Confirmation         string `json:"confirmation"`
	ExpectedConfirmation string `json:"expected_confirmation"`
}

type engineView struct {
	PIN                  string `json:"pin"`
	ServerCertificate    string `json:"server_certificate"`
	ClientCertificate    string `json:"client_certificate"`
	CI                   string `json:"ci"`
	Generator            string `json:"generator"`
	Yb                   string `json:"yb"`
	Share                string `json:"share"`
	K                    string `json:"k"`
	ISK                  string `json:"isk"`
	MACKey               string `json:"mac_key"`
	Confirmation         string `json:"confirmation"`
	ExpectedConfirmation string `json:"expected_confirmation"`
}

const vectorsDescription = "Test vectors of the KoeWire PIN exchange (docs/protocol.md «Pairing»): " +
	"CPACE-X25519-SHA512 of draft-irtf-cfrg-cpace-21, initiator A = client, responder B = engine, " +
	"PRS = the 6 ASCII digits of the PIN, CI = lv_cat(\"koecode-p4-pin/1\", SHA-256(server certificate DER), " +
	"SHA-256(client certificate DER)) as each side sees them, ADa = ADb = empty, " +
	"ISK = SHA-512(lv_cat(\"CPace255_ISK\", sid, K) || lv_cat(Ya, ADa) || lv_cat(Yb, ADb)), " +
	"mac_key = SHA-512(\"CPaceMac\" || sid || ISK), Ta = HMAC-SHA-512(mac_key, lv_cat(Ya, ADa)), " +
	"Tb = HMAC-SHA-512(mac_key, lv_cat(Yb, ADb)). All binary values are lowercase hex. " +
	"draft copies appendix B.1.1-B.1.5 of the draft (with its own ADa/ADb); low_order_shares are the shares " +
	"of B.1.10 a party must abort on (scalar_mult_vfy gives 32 zero bytes); scalar_mult_vfy has all of B.1.10 " +
	"(an empty result is the neutral element). generators go through both Elligator2 branches. exchanges are " +
	"whole runs where the messages are relayed as they are: a machine in the middle shows up as different " +
	"certificates in the two views. The certificates are throwaway Ed25519 ones made for this file. " +
	"Generated by the engine's internal/cpace: go test ./internal/cpace -run TestSharedVectors -update; " +
	"the same test, without -update, recomputes every derived value from the inputs."

// vectorScalar is a deterministic 32-byte value for the file.
func vectorScalar(label string) []byte {
	h := sha256.Sum256([]byte("koecode-p4-pin/1 vectors: " + label))
	return h[:]
}

// throwawayCertificate is a self-signed Ed25519 certificate from a fixed
// seed: the same bytes every time, never anyone's identity.
func throwawayCertificate(t *testing.T, name string) []byte {
	t.Helper()
	key := ed25519.NewKeyFromSeed(vectorScalar("certificate " + name))
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "koecode-vectors-" + name},
		NotBefore:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2046, 1, 1, 0, 0, 0, 0, time.UTC),
	}
	der, err := x509.CreateCertificate(bytes.NewReader(make([]byte, 64)), tmpl, tmpl, key.Public(), key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

func h(b []byte) string { return hex.EncodeToString(b) }

// runExchange is one whole exchange with the shares relayed as they are,
// each side with its own PIN and its own view of the certificates.
func runExchange(t *testing.T, name string, sid []byte, cPIN string, cServer, cClient []byte,
	ePIN string, eServer, eClient []byte, ya, yb []byte) exchangeVector {
	t.Helper()
	a, err := newInitiator(cPIN, ChannelID(cServer, cClient), sid, bytes.Clone(ya))
	if err != nil {
		t.Fatal(err)
	}
	b, err := newResponder(ePIN, ChannelID(eServer, eClient), sid, a.Share(), bytes.Clone(yb))
	if err != nil {
		t.Fatal(err)
	}
	ta, err := a.Confirm(b.Share())
	if err != nil {
		t.Fatal(err)
	}
	ex := exchangeVector{
		Name: name,
		SID:  h(sid),
		Client: clientView{
			PIN: cPIN, ServerCertificate: h(cServer), ClientCertificate: h(cClient),
			CI: h(a.ci), Generator: h(a.g), Ya: h(ya), Share: h(a.share), K: h(a.k),
			ISK: h(a.isk), MACKey: h(a.macKey), Confirmation: h(ta), ExpectedConfirmation: h(a.peer),
		},
		Engine: engineView{
			PIN: ePIN, ServerCertificate: h(eServer), ClientCertificate: h(eClient),
			CI: h(b.ci), Generator: h(b.g), Yb: h(yb), Share: h(b.share), K: h(b.k),
			ISK: h(b.isk), MACKey: h(b.macKey), Confirmation: h(b.own), ExpectedConfirmation: h(b.peer),
		},
	}
	tb, err := b.Verify(ta)
	ex.EngineAccepts = err == nil
	if ex.EngineAccepts {
		ex.ClientAccepts = a.Verify(tb) == nil
	}
	return ex
}

// buildVectors makes the whole file from the draft's values and fixed inputs.
func buildVectors(t *testing.T) vectorFile {
	t.Helper()
	f := vectorFile{
		Description: vectorsDescription,
		Protocol:    Protocol,
		CPace:       "CPACE-X25519-SHA512 draft-irtf-cfrg-cpace-21",
		Draft: draftVectors{
			PRS: draft.prs, CI: draft.ci, SID: draft.sid, ADa: draft.ada, ADb: draft.adb,
			GeneratorString: draft.generatorString, HashGeneratorString: draft.hashGeneratorString,
			DecodedFieldElement: draft.decodedFieldElement, Generator: draft.generator,
			Ya: draft.ya, ShareA: draft.shareA, Yb: draft.yb, ShareB: draft.shareB,
			K: draft.k, ISKIR: draft.iskIR,
		},
		ScalarMultVfy: scalarMultVectors{Scalar: draftLowOrder.scalar},
	}
	for _, c := range draftLowOrder.cases {
		f.ScalarMultVfy.Cases = append(f.ScalarMultVfy.Cases, scalarMultCase{U: c[0], Result: c[1]})
		if c[1] == "" {
			f.LowOrderShares = append(f.LowOrderShares, c[0])
		}
	}

	engine := throwawayCertificate(t, "engine")
	device := throwawayCertificate(t, "device")
	proxyServer := throwawayCertificate(t, "proxy-server")
	proxyClient := throwawayCertificate(t, "proxy-client")

	// Generators: until both branches are covered three times.
	count := map[bool]int{}
	for i := 0; count[true] < 3 || count[false] < 3; i++ {
		prs := []byte(pinFor(i))
		ci := ChannelID(engine, device)
		if i%2 == 1 {
			ci = ChannelID(proxyServer, device)
		}
		sid := vectorScalar("generator sid " + pinFor(i))[:SIDSize]
		gs := generatorString(dsi, prs, ci, sid, hashBlockSize)
		hs := sha512.Sum512(gs)
		branch := elligator2IsFirstBranch(decodeUCoordinate(hs[:fieldSize]))
		if count[branch] >= 3 {
			continue
		}
		count[branch]++
		f.Generators = append(f.Generators, generatorVector{
			PRS: h(prs), CI: h(ci), SID: h(sid), Generator: h(calculateGenerator(prs, ci, sid)), GX1IsSquare: branch,
		})
	}

	type run struct {
		name             string
		cPIN, ePIN       string
		cServer, cClient []byte
		eServer, eClient []byte
	}
	runs := []run{
		{"ok", "123456", "123456", engine, device, engine, device},
		{"ok_leading_zeros", "004217", "004217", engine, device, engine, device},
		{"wrong_pin", "123456", "123457", engine, device, engine, device},
		{"mitm_server_certificate", "123456", "123456", proxyServer, device, engine, device},
		{"mitm_client_certificate", "123456", "123456", engine, device, engine, proxyClient},
		{"mitm_both_certificates", "123456", "123456", proxyServer, device, engine, proxyClient},
	}
	for _, r := range runs {
		sid := vectorScalar("sid " + r.name)[:SIDSize]
		f.Exchanges = append(f.Exchanges, runExchange(t, r.name, sid,
			r.cPIN, r.cServer, r.cClient, r.ePIN, r.eServer, r.eClient,
			vectorScalar("ya "+r.name), vectorScalar("yb "+r.name)))
	}
	return f
}

// pinFor is the i-th 6-digit PIN of the generators.
func pinFor(i int) string {
	pins := []string{"000000", "123456", "999999", "314159", "271828", "100000", "555555", "042042"}
	if i < len(pins) {
		return pins[i]
	}
	return string(rune('0'+i%10)) + pins[i%len(pins)][1:]
}

// TestSharedVectors checks ../protocol/schema/koewire/vectors/pairing-pin.json: the draft's
// part equals the draft, and every derived value of the rest is recomputed
// from its inputs. With -update it rewrites the file first.
func TestSharedVectors(t *testing.T) {
	if *update {
		data, err := json.MarshalIndent(buildVectors(t), "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Dir(vectorsPath), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(vectorsPath, append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(vectorsPath)
	if err != nil {
		t.Fatalf("%v (go test ./internal/cpace -run TestSharedVectors -update writes it)", err)
	}
	var f vectorFile
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		t.Fatal(err)
	}
	if f.Protocol != Protocol {
		t.Errorf("protocol = %q", f.Protocol)
	}
	want := buildVectors(t)
	if f.Draft != want.Draft {
		t.Errorf("draft = %+v, want the draft's %+v", f.Draft, want.Draft)
	}
	checkScalarMult(t, f)
	checkGenerators(t, f.Generators)
	checkExchanges(t, f.Exchanges)
}

func checkScalarMult(t *testing.T, f vectorFile) {
	s := unhex(t, f.ScalarMultVfy.Scalar)
	aborts := 0
	for _, c := range f.ScalarMultVfy.Cases {
		got, err := scalarMultVfy(s, unhex(t, c.U))
		if c.Result == "" {
			aborts++
			if err != ErrInvalidShare {
				t.Errorf("scalar_mult_vfy(%s) does not abort", c.U)
			}
			continue
		}
		if err != nil || h(got) != c.Result {
			t.Errorf("scalar_mult_vfy(%s) = %x, %v; want %s", c.U, got, err, c.Result)
		}
	}
	if aborts != len(f.LowOrderShares) || aborts == 0 {
		t.Errorf("%d aborting cases, %d low_order_shares", aborts, len(f.LowOrderShares))
	}
	for _, u := range f.LowOrderShares {
		if CheckShare(unhex(t, u)) != ErrInvalidShare {
			t.Errorf("low order share %s accepted", u)
		}
		if _, err := NewResponder("123456", []byte("s"), []byte("c"), make([]byte, SIDSize), unhex(t, u), nil); err != ErrInvalidShare {
			t.Errorf("NewResponder with low order share %s: %v", u, err)
		}
	}
}

func checkGenerators(t *testing.T, gens []generatorVector) {
	branches := map[bool]bool{}
	for _, g := range gens {
		prs, ci, sid := unhex(t, g.PRS), unhex(t, g.CI), unhex(t, g.SID)
		if got := h(calculateGenerator(prs, ci, sid)); got != g.Generator {
			t.Errorf("generator(%s) = %s, want %s", g.PRS, got, g.Generator)
		}
		hs := sha512.Sum512(generatorString(dsi, prs, ci, sid, hashBlockSize))
		branch := elligator2IsFirstBranch(decodeUCoordinate(hs[:fieldSize]))
		if branch != g.GX1IsSquare {
			t.Errorf("generator(%s): gx1_is_square = %v, want %v", g.PRS, g.GX1IsSquare, branch)
		}
		branches[branch] = true
	}
	if !branches[true] || !branches[false] {
		t.Errorf("generators cover branches %v", branches)
	}
}

func checkExchanges(t *testing.T, exs []exchangeVector) {
	names := map[string]bool{}
	for _, ex := range exs {
		names[ex.Name] = true
		c, e := ex.Client, ex.Engine
		got := runExchange(t, ex.Name, unhex(t, ex.SID),
			c.PIN, unhex(t, c.ServerCertificate), unhex(t, c.ClientCertificate),
			e.PIN, unhex(t, e.ServerCertificate), unhex(t, e.ClientCertificate),
			unhex(t, c.Ya), unhex(t, e.Yb))
		if got != ex {
			t.Errorf("exchange %s:\n got %+v\nwant %+v", ex.Name, got, ex)
		}
	}
	for _, n := range []string{"ok", "wrong_pin", "mitm_server_certificate", "mitm_client_certificate"} {
		if !names[n] {
			t.Errorf("exchange %s missing", n)
		}
	}
	for _, ex := range exs {
		wantOK := ex.Name == "ok" || ex.Name == "ok_leading_zeros"
		if ex.EngineAccepts != wantOK || ex.ClientAccepts != wantOK {
			t.Errorf("exchange %s: engine_accepts %v client_accepts %v", ex.Name, ex.EngineAccepts, ex.ClientAccepts)
		}
	}
}
