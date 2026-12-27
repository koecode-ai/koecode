// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// Model is the language-neutral view of the schema that every generator reads.
// Everything in it is sorted, so generation is deterministic.
type Model struct {
	// Dir is the schema folder the model was loaded from.
	Dir string

	ProtocolVersion    int
	MinProtocolVersion int
	Messages           []*Message   // by Type
	Defs               []*Struct    // object defs, by name
	Enums              []*Enum      // named string enums (defs and inline enums), by name
	Methods            []*Method    // rpc methods, by name
	Texts              []*TextEntry // the text catalog (texts.yaml), by code
}

// Message is one messages/<type>.json.
type Message struct {
	Type        string // wire value of `type`
	Name        Name
	File        string
	Description string
	Direction   string // s2c, c2s, both
	Ephemeral   bool   // no seq and no replay (KoeWire: x-kind control or stream)
	Kind        string // KoeWire only: control, event or stream
	Area        string
	Capability  string
	Fields      []*Field
}

// Struct is an object type: a def, or the params/result of an rpc method.
type Struct struct {
	Name        Name
	File        string
	Description string
	Capability  string
	Internal    bool // x-internal: left out of the reference
	Fields      []*Field
}

// Enum is a named string enum: a def with `enum`, or an inline `enum` on a
// field, named after its owner and field.
type Enum struct {
	Name        Name
	File        string
	Description string
	Capability  string
	Internal    bool // x-internal: left out of the reference
	Values      []string
	Inline      bool
}

// Method is one rpc/<method>.json.
type Method struct {
	Method      string // engine.info
	Name        Name   // EngineInfo
	File        string
	Description string
	Area        string
	Capability  string
	Internal    bool // x-internal: left out of the reference
	// KoeWire only: who may call the method (x-auth, in schema order), who serves
	// it (x-callee) and how the engine runs it (x-concurrency).
	Auth        []string
	Callee      string
	Concurrency string
	// DeviceCapability is what a client must announce to serve a device rpc
	// (x-device-capability, required on x-callee client and only there).
	DeviceCapability string
	Params           *Struct // <Name>Params
	Result           *Struct // <Name>Result
}

// Field is one property of a message or struct, in declaration order.
type Field struct {
	Key         string // wire key, as written in the schema
	Name        Name
	Description string
	Required    bool
	Capability  string
	Format      string
	Type        *Type
	Min, Max    int64 // Inclusive field bounds. Max is zero for unbounded fields.
}

// Kind is the kind of a field's type.
type Kind int

const (
	KString Kind = iota
	KInt
	KBool
	KBytes  // x-encoding: bin
	KAny    // x-any: a free value
	KArray  // Elem
	KMap    // string → Elem
	KStruct // Ref names a def
	KEnum   // Ref names an enum
)

// Type is the type of a field or of an array/map element.
type Type struct {
	Kind Kind
	Elem *Type
	Ref  string // canonical name of the def or enum (KStruct, KEnum)
}

// Name keeps the words of an identifier so each generator can case it its
// own way (SessionID in Go, sessionId in Kotlin…).
type Name []string

// Pascal is the canonical, language-neutral name: SessionState.
func (n Name) Pascal() string {
	var b strings.Builder
	for _, w := range n {
		b.WriteString(strings.ToUpper(w[:1]) + w[1:])
	}
	return b.String()
}

var wordRE = regexp.MustCompile(`[A-Z]+[a-z0-9]*|[a-z0-9]+`)

// splitWords splits snake_case, dotted, kebab and camelCase names into
// lower-case words: "projectId" → [project id], "engine.info" → [engine info].
func splitWords(s string) Name {
	var words Name
	for _, part := range strings.FieldsFunc(s, func(r rune) bool { return r == '_' || r == '.' || r == '-' }) {
		for _, w := range wordRE.FindAllString(part, -1) {
			words = append(words, strings.ToLower(w))
		}
	}
	return words
}

func join(names ...Name) Name {
	var out Name
	for _, n := range names {
		out = append(out, n...)
	}
	return out
}

// schemaError is one problem found in the schema, named by file and field.
type schemaError struct {
	file, path, msg string
}

// String names the file with slashes on every system, as the schema's
// $ids and $refs name it.
func (e schemaError) String() string {
	file := filepath.ToSlash(e.file)
	if e.path == "" {
		return file + ": " + e.msg
	}
	return file + ": " + e.path + ": " + e.msg
}

type loader struct {
	dir   string
	errs  []schemaError
	model *Model
	defs  map[string]bool // def name → is an enum
	refs  []pendingRef
	caps  []pendingCap
	// devCaps are the x-device-capability values, checked against
	// defs/DeviceCapability.json once every def is read.
	devCaps []pendingCap
	inline  map[string]*Enum
	// internals are the files that carry x-internal, with their names.
	internals map[string]string
}

type pendingRef struct {
	file, path string
	t          *Type
}

type pendingCap struct {
	file, path, cap string
}

func (l *loader) errorf(file, path, format string, args ...any) {
	l.errs = append(l.errs, schemaError{file, path, fmt.Sprintf(format, args...)})
}

const metaschema = "https://json-schema.org/draft/2020-12/schema"

var (
	directions = map[string]bool{"s2c": true, "c2s": true, "both": true}
	methodRE   = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)+$`)
	defRE      = regexp.MustCompile(`^[A-Z][A-Za-z0-9]*$`)
	frameKinds = map[string]bool{"control": true, "event": true, "stream": true}
	// Values of the KoeWire method metadata, in documentation order.
	authRoles     = []string{"unauthenticated", "device", "cli", "desktop_app", "mac_app", "session"}
	callees       = []string{"engine", "client"}
	concurrencies = []string{"inline", "ordered", "parallel"}
)

// Defaults of the optional method metadata.
const (
	defaultCallee      = "engine"
	defaultConcurrency = "ordered"
)

// methodMetaKeys are the root keywords only rpc methods carry.
var methodMetaKeys = []string{"x-auth", "x-callee", "x-concurrency", "x-device-capability"}

// The rules of the catalog (../protocol/schema/koewire/README.md). Messages carry x-kind
// (control, event, stream) and only events are sequenced; rpc methods declare
// x-auth (required), x-callee and x-concurrency; there are no floating-point
// fields.
const (
	catalogName = "koewire"
	// IDBase is the $id prefix of every schema file.
	IDBase = "https://koecode.ai/schema/p5/"
)

var (
	// typeRE is the rule for message types; keyRE, for property names.
	typeRE = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z][a-z0-9_]*)*$`)
	keyRE  = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	// catalogFormats are the formats allowed, by format → JSON type.
	catalogFormats = map[string][]string{"uuid": {"string"}, "unix-ms": {"integer"}}
	// catalogAreas are the groups of messages and methods, in documentation
	// order.
	catalogAreas = []Area{
		{"connection", "Connection and resync"},
		{"pairing", "Pairing"},
		{"engine", "Engine"},
		{"devices", "Devices"},
		{"alerts", "Alerts"},
		{"remote", "Remote access"},
		{"projects", "Projects"},
		{"sessions", "Sessions"},
		{"chat", "Chat"},
		{"permissions", "Permissions and questions"},
		{"terminal", "Terminals"},
		{"voice", "Voice"},
		{"git", "Git"},
		{"files", "Files"},
		{"tasks", "Tasks"},
		{"knowledge", "Knowledge"},
		{"plans", "Plans"},
		{"koe", "Koe"},
		{"decisions", "Decisions"},
		{"autonomy_log", "Autonomy log"},
	}
)

// Area is a group of messages and methods, with its documentation title.
type Area struct{ Key, Title string }

func hasArea(a string) bool {
	return slices.ContainsFunc(catalogAreas, func(x Area) bool { return x.Key == a })
}

// Load reads and checks the KoeWire schema in dir (the ../protocol/schema/koewire folder). Every
// problem is reported, each naming its file and field.
func Load(dir string) (*Model, error) {
	l := &loader{dir: dir, model: &Model{Dir: dir}, defs: map[string]bool{}, inline: map[string]*Enum{}, internals: map[string]string{}}
	l.loadVersions()
	defFiles := l.readDir("defs")
	// Def names first, so that $refs and kinds resolve in any order.
	for _, f := range defFiles {
		if !defRE.MatchString(f.name) {
			l.errorf(f.path, "", "def file name must be PascalCase")
		}
		l.defs[f.name] = f.doc.vals["enum"] != nil
	}
	for _, f := range defFiles {
		l.loadDef(f)
	}
	for _, f := range l.readDir("messages") {
		l.loadMessage(f)
	}
	for _, f := range l.readDir("rpc") {
		l.loadMethod(f)
	}
	l.resolve()
	l.loadTexts()
	l.metaschema()
	if len(l.errs) > 0 {
		sort.Slice(l.errs, func(i, j int) bool { return l.errs[i].String() < l.errs[j].String() })
		msgs := make([]string, len(l.errs))
		for i, e := range l.errs {
			msgs[i] = e.String()
		}
		return nil, errors.New("invalid schema:\n  " + strings.Join(msgs, "\n  "))
	}
	m := l.model
	for _, e := range l.inline {
		m.Enums = append(m.Enums, e)
	}
	sort.Slice(m.Messages, func(i, j int) bool { return m.Messages[i].Type < m.Messages[j].Type })
	sort.Slice(m.Defs, func(i, j int) bool { return m.Defs[i].Name.Pascal() < m.Defs[j].Name.Pascal() })
	sort.Slice(m.Enums, func(i, j int) bool { return m.Enums[i].Name.Pascal() < m.Enums[j].Name.Pascal() })
	sort.Slice(m.Methods, func(i, j int) bool { return m.Methods[i].Method < m.Methods[j].Method })
	return m, nil
}

type schemaFile struct {
	name, path string
	rel        string // <dir>/<name>.json, for the generated code
	doc        *object
}

func (l *loader) readDir(sub string) []schemaFile {
	paths, err := filepath.Glob(filepath.Join(l.dir, sub, "*.json"))
	if err != nil {
		l.errorf(filepath.Join(l.dir, sub), "", "%v", err)
		return nil
	}
	sort.Strings(paths)
	var files []schemaFile
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			l.errorf(p, "", "%v", err)
			continue
		}
		v, err := parseOrdered(b)
		if err != nil {
			l.errorf(p, "", "not valid JSON: %v", err)
			continue
		}
		doc, ok := v.(*object)
		if !ok {
			l.errorf(p, "", "the document is not a JSON object")
			continue
		}
		name := strings.TrimSuffix(filepath.Base(p), ".json")
		files = append(files, schemaFile{name: name, path: p, rel: sub + "/" + name + ".json", doc: doc})
		l.checkHeader(sub, name, p, doc)
	}
	return files
}

func (l *loader) loadVersions() {
	p := filepath.Join(l.dir, "koecode.asyncapi.yaml")
	b, err := os.ReadFile(p)
	if err != nil {
		l.errorf(p, "", "%v", err)
		return
	}
	var doc struct {
		Info struct {
			Protocol    int `yaml:"x-protocol-version"`
			MinProtocol int `yaml:"x-min-protocol-version"`
		} `yaml:"info"`
	}
	if err := yaml.Unmarshal(b, &doc); err != nil {
		l.errorf(p, "", "%v", err)
		return
	}
	if doc.Info.Protocol < 1 || doc.Info.MinProtocol < 1 || doc.Info.MinProtocol > doc.Info.Protocol {
		l.errorf(p, "info", "x-protocol-version and x-min-protocol-version must be set, with min ≤ version")
	}
	l.model.ProtocolVersion = doc.Info.Protocol
	l.model.MinProtocolVersion = doc.Info.MinProtocol
}

func (l *loader) checkHeader(sub, name, path string, doc *object) {
	if v, _ := doc.get("$schema"); v != metaschema {
		l.errorf(path, "$schema", "must be %s", metaschema)
	}
	if v, _ := doc.get("$id"); v != IDBase+sub+"/"+name+".json" {
		l.errorf(path, "$id", "must be %s%s/%s.json", IDBase, sub, name)
	}
	if v, _ := doc.get("title"); v != name {
		l.errorf(path, "title", "must be the file name %q", name)
	}
	if v, _ := doc.get("description"); v == nil || v == "" {
		l.errorf(path, "description", "missing")
	}
}

// Keywords allowed on every node, and those allowed only on a file's root.
var (
	nodeKeys = map[string]bool{
		"$ref": true, "title": true, "description": true, "type": true, "properties": true,
		"required": true, "items": true, "enum": true, "additionalProperties": true, "format": true,
		"x-encoding": true, "x-any": true, "x-capability": true, "deprecated": true,
	}
	rootKeys = map[string]bool{
		"$schema": true, "$id": true, "x-direction": true, "x-ephemeral": true, "x-kind": true, "x-area": true,
		"x-auth": true, "x-callee": true, "x-concurrency": true, "x-device-capability": true,
		"x-internal": true,
	}
)

// Only direct fields support bounds. Array items and map values use
// their own defs when they need constraints.
var boundKeys = map[string]bool{
	"minLength": true, "maxLength": true, "maxItems": true,
	"minimum": true, "maximum": true,
}

func (l *loader) fieldBounds(file, path string, n *object, f *Field) {
	for _, k := range n.keys {
		var kind Kind
		switch k {
		case "minLength", "maxLength":
			kind = KString
		case "minimum", "maximum":
			kind = KInt
		case "maxItems":
			kind = KArray
		default:
			continue
		}
		num, _ := n.vals[k].(json.Number)
		value, err := num.Int64()
		if err != nil || value < 0 || f.Type.Kind != kind {
			l.errorf(file, joinPath(path, k), "invalid bound or incompatible field type")
			continue
		}
		switch k {
		case "minimum", "minLength":
			f.Min = value
		default:
			if value == 0 {
				l.errorf(file, joinPath(path, k), "upper bound must be positive")
			}
			f.Max = value
		}
	}
	hasMin := n.vals["minimum"] != nil || n.vals["minLength"] != nil
	hasMax := f.Max > 0
	if f.Min > f.Max || (hasMin && !hasMax) || (f.Type.Kind == KInt && hasMin != hasMax) {
		l.errorf(file, path, "missing or inconsistent field bounds")
	}
}

func (l *loader) checkKeys(file, path string, n *object, extra map[string]bool) {
	if v, ok := n.get("deprecated"); ok {
		desc, _ := n.get("description")
		if s, _ := desc.(string); v != true || !strings.HasPrefix(s, "Deprecated: ") {
			l.errorf(file, path, `"deprecated" is true, with a description that starts with "Deprecated: " and says what replaces it`)
		}
	}
	for _, k := range n.keys {
		if nodeKeys[k] || extra[k] {
			continue
		}
		l.errorf(file, path, "keyword %q is outside the subset koegen supports", k)
	}
}

func (l *loader) str(file, path string, n *object, key string) string {
	v, ok := n.get(key)
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		l.errorf(file, joinPath(path, key), "must be a string")
	}
	return s
}

func (l *loader) capability(file, path string, n *object) string {
	c := l.str(file, path, n, "x-capability")
	if c != "" {
		l.caps = append(l.caps, pendingCap{file, joinPath(path, "x-capability"), c})
	}
	return c
}

func joinPath(path, key string) string {
	if path == "" {
		return key
	}
	return path + "." + key
}

// properties reads the properties and required of an object node.
func (l *loader) properties(file, path string, n *object, owner Name, forbid ...string) []*Field {
	pv, ok := n.get("properties")
	if !ok {
		l.errorf(file, joinPath(path, "properties"), "missing")
		return nil
	}
	props, ok := pv.(*object)
	if !ok {
		l.errorf(file, joinPath(path, "properties"), "must be an object")
		return nil
	}
	if _, ok := n.get("additionalProperties"); ok {
		l.errorf(file, joinPath(path, "additionalProperties"), "not allowed next to properties")
	}
	var fields []*Field
	byKey := map[string]*Field{}
	seen := map[string]string{}
	for _, key := range props.keys {
		fpath := joinPath(path, "properties."+key)
		if !keyRE.MatchString(key) {
			l.errorf(file, fpath, "property name must match %s", keyRE)
			continue
		}
		for _, f := range forbid {
			if key == f {
				l.errorf(file, fpath, "%q belongs to the frame, not to the message", key)
			}
		}
		fn, ok := props.vals[key].(*object)
		if !ok {
			l.errorf(file, fpath, "must be an object")
			continue
		}
		name := splitWords(key)
		if other, dup := seen[name.Pascal()]; dup {
			l.errorf(file, fpath, "name collides with property %q", other)
		}
		seen[name.Pascal()] = key
		f := &Field{
			Key:         key,
			Name:        name,
			Description: l.str(file, fpath, fn, "description"),
			Capability:  l.capability(file, fpath, fn),
			Format:      l.str(file, fpath, fn, "format"),
		}
		if f.Description == "" {
			l.errorf(file, joinPath(fpath, "description"), "missing")
		}
		f.Type = l.parseType(file, fpath, fn, join(owner, name), boundKeys)
		l.fieldBounds(file, fpath, fn, f)
		fields = append(fields, f)
		byKey[key] = f
	}
	if rv, ok := n.get("required"); ok {
		req, ok := rv.([]any)
		if !ok {
			l.errorf(file, joinPath(path, "required"), "must be an array of property names")
		}
		for _, r := range req {
			key, _ := r.(string)
			f, ok := byKey[key]
			switch {
			case !ok:
				l.errorf(file, joinPath(path, "required"), "%v is not a property", r)
			case f.Required:
				l.errorf(file, joinPath(path, "required"), "%q listed twice", key)
			default:
				f.Required = true
			}
		}
	}
	return fields
}

// parseType reads the type of a field, array item or map value. name is the
// name an inline enum takes.
func (l *loader) parseType(file, path string, n *object, name Name, extra map[string]bool) *Type {
	l.checkKeys(file, path, n, extra)
	if v, ok := n.get("x-encoding"); ok && v != "bin" {
		l.errorf(file, joinPath(path, "x-encoding"), "only \"bin\" is supported")
	}
	if v, ok := n.get("x-any"); ok && v != true {
		l.errorf(file, joinPath(path, "x-any"), "must be true when present")
	}
	if v, ok := n.get("$ref"); ok {
		ref, _ := v.(string)
		def, found := strings.CutPrefix(ref, "../defs/")
		def, isJSON := strings.CutSuffix(def, ".json")
		for _, k := range []string{"type", "properties", "items", "enum", "additionalProperties", "format", "x-any", "x-encoding"} {
			if _, ok := n.get(k); ok {
				l.errorf(file, joinPath(path, k), "not allowed next to $ref")
			}
		}
		if !found || !isJSON {
			l.errorf(file, joinPath(path, "$ref"), "must be ../defs/<Name>.json, got %q", ref)
			return &Type{Kind: KString}
		}
		t := &Type{Kind: KStruct, Ref: def}
		l.refs = append(l.refs, pendingRef{file, joinPath(path, "$ref"), t})
		return t
	}
	typ := l.str(file, path, n, "type")
	format := l.str(file, path, n, "format")
	_, hasEnum := n.get("enum")
	_, hasBin := n.get("x-encoding")
	isAny := n.vals["x-any"] == true
	if format != "" && !slices.Contains(catalogFormats[format], typ) {
		var allowed []string
		for f, ts := range catalogFormats {
			allowed = append(allowed, f+" on "+strings.Join(ts, "/"))
		}
		sort.Strings(allowed)
		l.errorf(file, joinPath(path, "format"), "format %q is not supported on type %q (%s)", format, typ, strings.Join(allowed, ", "))
	}
	if hasEnum && typ != "string" {
		l.errorf(file, joinPath(path, "enum"), "enum is only supported on strings")
	}
	if hasBin && typ != "string" {
		l.errorf(file, joinPath(path, "x-encoding"), "x-encoding is only supported on strings")
	}
	for _, k := range []string{"properties", "required"} {
		if _, ok := n.get(k); ok {
			l.errorf(file, joinPath(path, k), "nested object: make it a def in defs/ and use $ref")
		}
	}
	if _, ok := n.get("items"); ok && typ != "array" {
		l.errorf(file, joinPath(path, "items"), "items is only allowed on arrays")
	}
	if _, ok := n.get("additionalProperties"); ok && typ != "object" {
		l.errorf(file, joinPath(path, "additionalProperties"), "additionalProperties is only allowed on objects")
	}
	switch {
	case isAny && typ == "object":
		if _, ok := n.get("additionalProperties"); ok {
			l.errorf(file, joinPath(path, "additionalProperties"), "not allowed on an x-any object")
		}
		return &Type{Kind: KMap, Elem: &Type{Kind: KAny}}
	case isAny:
		if typ != "" {
			l.errorf(file, joinPath(path, "type"), "an x-any value has no type, or type object")
		}
		return &Type{Kind: KAny}
	}
	switch typ {
	case "string":
		if hasBin {
			return &Type{Kind: KBytes}
		}
		if hasEnum {
			return l.inlineEnum(file, path, n, name)
		}
		return &Type{Kind: KString}
	case "integer":
		return &Type{Kind: KInt}
	case "number":
		l.errorf(file, joinPath(path, "type"), "%s has no floating-point fields: use integer (times are unix-ms)", catalogName)
		return &Type{Kind: KAny} // never generated: Load fails
	case "boolean":
		return &Type{Kind: KBool}
	case "array":
		iv, ok := n.get("items")
		items, isObj := iv.(*object)
		if !ok || !isObj {
			l.errorf(file, joinPath(path, "items"), "an array needs an items schema")
			return &Type{Kind: KArray, Elem: &Type{Kind: KAny}}
		}
		return &Type{Kind: KArray, Elem: l.parseType(file, joinPath(path, "items"), items, name, nil)}
	case "object":
		av, ok := n.get("additionalProperties")
		ap, isObj := av.(*object)
		if !ok || !isObj {
			l.errorf(file, path, "nested object: make it a def in defs/ and use $ref, or give it an additionalProperties schema for a map")
			return &Type{Kind: KMap, Elem: &Type{Kind: KAny}}
		}
		return &Type{Kind: KMap, Elem: l.parseType(file, joinPath(path, "additionalProperties"), ap, name, nil)}
	case "":
		l.errorf(file, joinPath(path, "type"), "missing (or use $ref / x-any)")
	default:
		l.errorf(file, joinPath(path, "type"), "type %q is not supported", typ)
	}
	return &Type{Kind: KString}
}

// rel is a schema file's path relative to the schema folder.
func (l *loader) rel(file string) string {
	r, err := filepath.Rel(l.dir, file)
	if err != nil {
		return file
	}
	return filepath.ToSlash(r)
}

func (l *loader) enumValues(file, path string, n *object) []string {
	ev, _ := n.get("enum")
	arr, ok := ev.([]any)
	if !ok || len(arr) == 0 {
		l.errorf(file, joinPath(path, "enum"), "must be a non-empty array of strings")
		return nil
	}
	var vals []string
	seen := map[string]bool{}
	for i, v := range arr {
		s, ok := v.(string)
		switch {
		case !ok || s == "":
			l.errorf(file, fmt.Sprintf("%s[%d]", joinPath(path, "enum"), i), "enum values must be non-empty strings")
		case seen[s]:
			l.errorf(file, fmt.Sprintf("%s[%d]", joinPath(path, "enum"), i), "duplicate value %q", s)
		default:
			seen[s] = true
			vals = append(vals, s)
		}
	}
	return vals
}

func (l *loader) inlineEnum(file, path string, n *object, name Name) *Type {
	e := &Enum{
		Name:        name,
		File:        l.rel(file),
		Description: l.str(file, path, n, "description"),
		Values:      l.enumValues(file, path, n),
		Inline:      true,
	}
	key := name.Pascal()
	if _, dup := l.inline[key]; dup {
		l.errorf(file, path, "inline enum name %s is already taken", key)
	}
	l.inline[key] = e
	return &Type{Kind: KEnum, Ref: key}
}

func (l *loader) loadDef(f schemaFile) {
	n := f.doc
	l.checkKeys(f.path, "", n, rootKeys)
	for _, k := range []string{"x-direction", "x-ephemeral", "x-kind", "x-area"} {
		if _, ok := n.get(k); ok {
			l.errorf(f.path, k, "only messages carry %s", k)
		}
	}
	l.noMethodMeta(f.path, n)
	desc := l.str(f.path, "", n, "description")
	capName := l.capability(f.path, "", n)
	internal := l.internal(f, n)
	name := splitWords(f.name)
	switch l.str(f.path, "", n, "type") {
	case "string":
		if _, ok := n.get("enum"); !ok {
			l.errorf(f.path, "enum", "a string def must be an enum")
		}
		l.model.Enums = append(l.model.Enums, &Enum{
			Name: name, File: f.rel, Description: desc, Capability: capName, Internal: internal,
			Values: l.enumValues(f.path, "", n),
		})
	case "object":
		if _, ok := n.get("enum"); ok {
			l.errorf(f.path, "enum", "enum is only supported on strings")
		}
		l.model.Defs = append(l.model.Defs, &Struct{
			Name: name, File: f.rel, Description: desc, Capability: capName, Internal: internal,
			Fields: l.properties(f.path, "", n, name),
		})
	default:
		l.errorf(f.path, "type", "a def is an object with properties or a string enum")
	}
}

func (l *loader) loadMessage(f schemaFile) {
	n := f.doc
	l.checkKeys(f.path, "", n, rootKeys)
	if !typeRE.MatchString(f.name) {
		l.errorf(f.path, "", "message file name must be dotted snake_case (it is the value of `type`)")
	}
	if l.str(f.path, "", n, "type") != "object" {
		l.errorf(f.path, "type", "a message is an object")
	}
	for _, k := range []string{"enum", "items", "$ref", "x-any", "x-encoding", "format", "additionalProperties"} {
		if _, ok := n.get(k); ok {
			l.errorf(f.path, k, "not allowed on a message")
		}
	}
	l.noMethodMeta(f.path, n)
	if l.internal(f, n) {
		l.errorf(f.path, "x-internal", "only methods and defs carry x-internal")
	}
	dir := l.str(f.path, "", n, "x-direction")
	if !directions[dir] {
		l.errorf(f.path, "x-direction", "must be s2c, c2s or both")
	}
	if _, ok := n.get("x-ephemeral"); ok {
		l.errorf(f.path, "x-ephemeral", "not used in %s: x-kind says it", catalogName)
	}
	kind := l.str(f.path, "", n, "x-kind")
	if !frameKinds[kind] {
		l.errorf(f.path, "x-kind", "must be control, event or stream")
	}
	if kind == "event" && dir != "s2c" {
		l.errorf(f.path, "x-kind", "events go from the engine to the client (x-direction s2c)")
	}
	eph := kind != "event"
	area := l.str(f.path, "", n, "x-area")
	if !hasArea(area) {
		l.errorf(f.path, "x-area", "unknown area %q", area)
	}
	name := splitWords(f.name)
	l.model.Messages = append(l.model.Messages, &Message{
		Type: f.name, Name: name, File: f.rel,
		Description: l.str(f.path, "", n, "description"),
		Direction:   dir, Ephemeral: eph, Kind: kind, Area: area,
		Capability: l.capability(f.path, "", n),
		Fields:     l.properties(f.path, "", n, name, "type", "seq"),
	})
}

func (l *loader) loadMethod(f schemaFile) {
	n := f.doc
	l.checkKeys(f.path, "", n, rootKeys)
	if !methodRE.MatchString(f.name) {
		l.errorf(f.path, "", "rpc file name must be the method name, dotted lower case (engine.info)")
	}
	for _, k := range []string{"x-direction", "x-ephemeral", "x-kind"} {
		if _, ok := n.get(k); ok {
			l.errorf(f.path, k, "rpc methods ride on the rpc envelope and carry no %s", k)
		}
	}
	area := l.str(f.path, "", n, "x-area")
	if !hasArea(area) {
		l.errorf(f.path, "x-area", "unknown area %q", area)
	}
	name := splitWords(f.name)
	m := &Method{
		Method: f.name, Name: name, File: f.rel, Area: area,
		Description: l.str(f.path, "", n, "description"),
		Capability:  l.capability(f.path, "", n),
		Internal:    l.internal(f, n),
	}
	m.Auth = l.roles(f.path, n)
	m.Callee = l.oneOf(f.path, n, "x-callee", callees, defaultCallee)
	m.Concurrency = l.oneOf(f.path, n, "x-concurrency", concurrencies, defaultConcurrency)
	m.DeviceCapability = l.deviceCapability(f.path, n, m)
	props, _ := n.vals["properties"].(*object)
	if props == nil || len(props.keys) != 2 || props.vals["params"] == nil || props.vals["result"] == nil {
		l.errorf(f.path, "properties", "an rpc method has exactly two properties, params and result")
		return
	}
	part := func(key string) *Struct {
		path := "properties." + key
		pn, ok := props.vals[key].(*object)
		if !ok {
			l.errorf(f.path, path, "must be an object schema")
			return &Struct{}
		}
		l.checkKeys(f.path, path, pn, nil)
		if l.str(f.path, path, pn, "type") != "object" {
			l.errorf(f.path, joinPath(path, "type"), "must be object")
		}
		sname := join(name, Name{key})
		return &Struct{
			Name: sname, File: f.rel, Capability: m.Capability,
			Description: l.str(f.path, path, pn, "description"),
			Fields:      l.properties(f.path, path, pn, sname),
		}
	}
	m.Params = part("params")
	m.Result = part("result")
	l.model.Methods = append(l.model.Methods, m)
}

// deviceCapability reads x-device-capability: a device rpc (x-callee
// client) must name the DeviceCapability a client announces to serve it, and
// an engine method carries none. Its description says it too, in the words
// «Device capability: `<value>`.», and the two must agree. The value is
// checked against defs/DeviceCapability.json in resolve.
func (l *loader) deviceCapability(file string, n *object, m *Method) string {
	const key = "x-device-capability"
	v, has := n.get(key)
	switch {
	case m.Callee != "client" && has:
		l.errorf(file, key, "only device rpcs (x-callee client) carry %s", key)
		return ""
	case m.Callee != "client":
		return ""
	case !has:
		l.errorf(file, key, "missing: a device rpc (x-callee client) names the DeviceCapability a client must announce to serve it")
		return ""
	}
	dc, ok := v.(string)
	if !ok {
		l.errorf(file, key, "must be a string")
		return ""
	}
	l.devCaps = append(l.devCaps, pendingCap{file, key, dc})
	if prose := "Device capability: `" + dc + "`."; !strings.Contains(m.Description, prose) {
		l.errorf(file, "description", "must say %q, as its %s does", prose, key)
	}
	return dc
}

// internal reads x-internal: a method, or a def only such methods use, that
// the engine keeps for one client of its own and the reference leaves out.
func (l *loader) internal(f schemaFile, n *object) bool {
	v, ok := n.get("x-internal")
	if !ok {
		return false
	}
	if v != true {
		l.errorf(f.path, "x-internal", "must be true")
		return false
	}
	l.internals[f.path] = f.name
	return true
}

// noMethodMeta reports the method metadata on a def or a message.
func (l *loader) noMethodMeta(file string, n *object) {
	for _, k := range methodMetaKeys {
		if _, ok := n.get(k); ok {
			l.errorf(file, k, "only rpc methods carry %s", k)
		}
	}
}

// roles reads x-auth: a non-empty list of distinct roles.
func (l *loader) roles(file string, n *object) []string {
	v, ok := n.get("x-auth")
	if !ok {
		l.errorf(file, "x-auth", "missing: list the roles that may call the method (%s)", strings.Join(authRoles, ", "))
		return nil
	}
	arr, ok := v.([]any)
	if !ok || len(arr) == 0 {
		l.errorf(file, "x-auth", "must be a non-empty array of roles (%s)", strings.Join(authRoles, ", "))
		return nil
	}
	var out []string
	for i, r := range arr {
		path := fmt.Sprintf("x-auth[%d]", i)
		s, _ := r.(string)
		switch {
		case !slices.Contains(authRoles, s):
			l.errorf(file, path, "unknown role %v (%s)", r, strings.Join(authRoles, ", "))
		case slices.Contains(out, s):
			l.errorf(file, path, "role %q listed twice", s)
		default:
			out = append(out, s)
		}
	}
	return out
}

// oneOf reads an optional string keyword that takes one of values.
func (l *loader) oneOf(file string, n *object, key string, values []string, def string) string {
	if _, ok := n.get(key); !ok {
		return def
	}
	s := l.str(file, "", n, key)
	if !slices.Contains(values, s) {
		l.errorf(file, key, "must be %s", strings.Join(values, ", "))
		return def
	}
	return s
}

// resolve checks $refs and capabilities, and that no two types share a name.
func (l *loader) resolve() {
	internalDefs := map[string]bool{}
	for _, name := range l.internals {
		internalDefs[name] = true
	}
	for _, r := range l.refs {
		if _, internal := l.internals[r.file]; internalDefs[r.t.Ref] && !internal {
			l.errorf(r.file, r.path, "def %s is internal (x-internal) and this is not", r.t.Ref)
		}
		isEnum, ok := l.defs[r.t.Ref]
		switch {
		case !ok:
			l.errorf(r.file, r.path, "def %s does not exist in defs/", r.t.Ref)
		case isEnum:
			r.t.Kind = KEnum
		}
	}
	caps := map[string]bool{}
	for _, e := range l.model.Enums {
		if e.Name.Pascal() == "Capability" {
			for _, v := range e.Values {
				caps[v] = true
			}
		}
	}
	for _, c := range l.caps {
		if !caps[c.cap] {
			l.errorf(c.file, c.path, "%q is not a value of defs/Capability.json", c.cap)
		}
	}
	devCaps := map[string]bool{}
	for _, e := range l.model.Enums {
		if e.Name.Pascal() == "DeviceCapability" {
			for _, v := range e.Values {
				devCaps[v] = true
			}
		}
	}
	for _, c := range l.devCaps {
		if !devCaps[c.cap] {
			l.errorf(c.file, c.path, "%q is not a value of defs/DeviceCapability.json", c.cap)
		}
	}
	owner := map[string]string{}
	claim := func(name Name, file string) {
		key := strings.ToLower(name.Pascal())
		if prev, ok := owner[key]; ok {
			l.errorf(file, "", "type name %s collides with the one from %s", name.Pascal(), prev)
			return
		}
		owner[key] = file
	}
	for _, m := range l.model.Messages {
		claim(m.Name, m.File)
	}
	for _, d := range l.model.Defs {
		claim(d.Name, d.File)
	}
	for _, e := range l.model.Enums {
		claim(e.Name, e.File)
	}
	for _, e := range l.inline {
		claim(e.Name, e.File)
	}
	for _, m := range l.model.Methods {
		claim(m.Params.Name, m.File)
		claim(m.Result.Name, m.File)
	}
}

// enumCaseName reserves Unknown for unrecognized values in Swift and Kotlin.
// A literal "unknown" declared by the schema is a known value.
func enumCaseName(value string) Name {
	if value == "unknown" {
		return Name{"explicitly", "unknown"}
	}
	return splitWords(value)
}
