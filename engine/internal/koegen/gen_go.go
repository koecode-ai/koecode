// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"fmt"
	"go/format"
	"strings"
)

// The Go generator writes <goDir>/*_gen.go. The hand-written runtime of that
// package (wire.go, convert.go, rpc.go) provides the converters the
// generated code calls (req, opt, convString…).

// goInitialisms are the words Go spells in capitals (SessionID, RPCResult).
var goInitialisms = map[string]string{
	"id": "ID", "ids": "IDs", "url": "URL", "uri": "URI", "rpc": "RPC", "tts": "TTS",
	"os": "OS", "pty": "PTY", "uuid": "UUID", "json": "JSON", "api": "API", "http": "HTTP",
	"ip": "IP", "pid": "PID", "cpu": "CPU", "ui": "UI", "tls": "TLS", "ssh": "SSH", "cli": "CLI",
}

func goName(n Name) string {
	var b strings.Builder
	for _, w := range n {
		if up, ok := goInitialisms[w]; ok {
			b.WriteString(up)
		} else {
			b.WriteString(strings.ToUpper(w[:1]) + w[1:])
		}
	}
	return b.String()
}

type goGen struct{ namer }

// newGoGen names every type in Go; collisions are left in err.
func newGoGen(m *Model) *goGen {
	g := &goGen{newNamer(m, "Go", "Go identifier", goRuntimeNames)}
	for _, id := range methodsGenNames() {
		g.claim(id, "methods_gen.go")
	}
	g.declareNames()
	return g
}

func generateGo(m *Model) (output, error) {
	g := newGoGen(m)
	if err := g.failed("Go name collisions"); err != nil {
		return output{}, err
	}
	files := map[string][]byte{}
	srcs := map[string]string{
		"messages_gen.go": g.messagesFile(),
		"defs_gen.go":     g.defsFile(),
		"rpc_gen.go":      g.rpcFile(),
		"registry_gen.go": g.registryFile(),
		"methods_gen.go":  g.methodsFile(),
	}
	for name, src := range srcs {
		b, err := format.Source([]byte(src))
		if err != nil {
			return output{}, fmt.Errorf("%s: %v\n%s", name, err, src)
		}
		files[goDir+"/"+name] = b
	}
	src, err := goTextsFile(m)
	if err != nil {
		return output{}, err
	}
	files[textsGoDir+"/texts_gen.go"] = []byte(src)
	return output{files: files, owned: []string{goDir + "/*_gen.go", textsGoDir + "/*_gen.go"}}, nil
}

// Hand-written identifiers of the runtime that generated names must avoid.
var goRuntimeNames = []string{
	"MessageType", "Message", "Frame", "NewFrame", "Unknown", "Direction", "ServerToClient",
	"ClientToServer", "Both", "MessageInfo", "LookupMessage", "FieldError", "DecodeError",
	"ErrNotAFrame", "ErrNoType", "IsMessagePack", "Decode", "Encode", "EncodeJSON",
	"NewRPCError", "ProtocolVersion", "MinProtocolVersion", "RPCMethods",
	"Kind", "KindControl", "KindEvent", "KindStream", "ToMap",
	"RPCMethod", "AnyRPCMethod", "RPCMethodByName",
}

// methodMetaTypes are the Go types of methods_gen.go and the schema values of
// their constants.
var methodMetaTypes = []struct {
	name, doc string
	values    []string
}{
	{"Role", "Role is who may call a method: the values of x-auth.", authRoles},
	{"Callee", "Callee is who serves a method (x-callee): the engine, or the client for a device rpc.", callees},
	{"Concurrency", "Concurrency is how the engine runs a call (x-concurrency): inline on the connection's reader,\nordered on the connection's serial queue, or parallel on its own goroutine.", concurrencies},
}

// methodsGenNames are the identifiers methods_gen.go declares.
func methodsGenNames() []string {
	ids := []string{"MethodInfo", "Methods"}
	for _, t := range methodMetaTypes {
		ids = append(ids, t.name)
		for _, v := range t.values {
			ids = append(ids, goConst(t.name, v))
		}
	}
	return ids
}

func (g *goGen) declareNames() {
	g.namer.declareNames(nameRules{
		typeName: func(n Name, _ string) string { return goName(n) },
		member:   goName,
		reserved: func(fn string, isMessage bool) bool { return isMessage && fn == "MessageType" },
		message:  func(msg *Message) { g.claim("Type"+goName(msg.Name), msg.File) },
		method: func(mt *Method) {
			for _, p := range []string{"Method%s", "RPC%s"} {
				g.claim(fmt.Sprintf(p, goName(mt.Name)), mt.File)
			}
		},
		enum: func(e *Enum, gn string) {
			for _, v := range e.Values {
				g.claim(goConst(gn, v), e.File+" enum value "+v)
			}
		},
	})
}

// goPrims are the Go types of the primitive kinds.
var goPrims = map[Kind]string{KString: "string", KInt: "int64", KBool: "bool", KBytes: "[]byte", KAny: "any"}

func (g *goGen) typeName(t *Type) string {
	return spelling{
		prims: goPrims,
		array: wrap("[]", ""),
		dict:  wrap("map[string]", ""),
		other: func(t *Type) string { return g.types[t.Ref] },
	}.of(t)
}

// nilable kinds are optional without a pointer.
func nilable(t *Type) bool {
	switch t.Kind {
	case KArray, KMap, KBytes, KAny:
		return true
	}
	return false
}

func (g *goGen) fieldType(f *Field) string {
	if f.Required || nilable(f.Type) {
		return g.typeName(f.Type)
	}
	return "*" + g.typeName(f.Type)
}

func (g *goGen) fieldConv(f *Field) string {
	if f.Max == 0 {
		return g.conv(f.Type)
	}
	switch f.Type.Kind {
	case KString:
		return fmt.Sprintf("boundedString(%d,%d)", f.Min, f.Max)
	case KInt:
		return fmt.Sprintf("boundedInt(%d,%d)", f.Min, f.Max)
	case KArray:
		return fmt.Sprintf("boundedSlice(%d,%s)", f.Max, g.conv(f.Type))
	}
	panic("unsupported field bounds")
}

// conv is the converter (convert.go) that reads a value of type t.
func (g *goGen) conv(t *Type) string {
	composite := func(fn string) func(*Type, string) string {
		return func(elem *Type, e string) string { return fmt.Sprintf("%s[%s](%s)", fn, g.typeName(elem), e) }
	}
	return spelling{
		prims: map[Kind]string{KString: "convString", KInt: "convInt", KBool: "convBool", KBytes: "convBytes", KAny: "convAny"},
		array: composite("convSlice"),
		dict:  composite("convMap"),
		other: func(t *Type) string {
			n := g.typeName(t)
			if t.Kind == KEnum {
				return fmt.Sprintf("convEnum[%s]", n)
			}
			return fmt.Sprintf("convStruct[%s, *%s]", n, n)
		},
	}.of(t)
}

// enc is the expression that turns expr (an addressable value of type t)
// into what goes in the frame map.
func (g *goGen) enc(t *Type, expr string) string {
	switch t.Kind {
	case KBytes:
		return "nonNilBytes(" + expr + ")"
	case KEnum:
		return "string(" + expr + ")"
	case KStruct:
		return expr + ".toMap()"
	case KArray:
		return fmt.Sprintf("encSlice(%s, func(e *%s) any { return %s })", expr, g.typeName(t.Elem), g.enc(t.Elem, "(*e)"))
	case KMap:
		return fmt.Sprintf("encMap(%s, func(e *%s) any { return %s })", expr, g.typeName(t.Elem), g.enc(t.Elem, "(*e)"))
	default:
		return expr
	}
}

func comment(b *strings.Builder, indent, text string) { docLines(b, indent, "//", text) }

func header(b *strings.Builder) {
	generatedHeader(b, spdxEngine)
	fmt.Fprintf(b, "package %s\n\n", goPackage)
}

func fieldDoc(f *Field) string {
	var notes []string
	if f.Required {
		notes = append(notes, "required")
	}
	if f.Format != "" {
		notes = append(notes, "format "+f.Format)
	}
	if f.Capability != "" {
		notes = append(notes, "capability "+f.Capability)
	}
	if len(notes) == 0 {
		return f.Description
	}
	return f.Description + "\n(" + strings.Join(notes, ", ") + ")"
}

// structDecl writes a struct with its decode and toMap methods.
func (g *goGen) structDecl(b *strings.Builder, gn string, fields []*Field) {
	fmt.Fprintf(b, "type %s struct {\n", gn)
	for i, f := range fields {
		if i > 0 {
			b.WriteString("\n")
		}
		comment(b, "\t", fieldDoc(f))
		tag := f.Key
		if !f.Required {
			tag += ",omitempty"
		}
		fmt.Fprintf(b, "\t%s %s `msgpack:%q json:%q`\n", goName(f.Name), g.fieldType(f), tag, tag)
	}
	b.WriteString("}\n\n")

	fmt.Fprintf(b, "func (x *%s) decode(d *decoder, m map[string]any) error {\n", gn)
	for _, f := range fields {
		fn := "opt"
		switch {
		case f.Required:
			fn = "req"
		case nilable(f.Type):
			fn = "optVal"
		}
		fmt.Fprintf(b, "\tif err := %s[%s](d, m, %q, %s, &x.%s); err != nil {\n\t\treturn err\n\t}\n",
			fn, g.typeName(f.Type), f.Key, g.fieldConv(f), goName(f.Name))
	}
	b.WriteString("\treturn nil\n}\n\n")

	fmt.Fprintf(b, "func (x *%s) toMap() map[string]any {\n", gn)
	fmt.Fprintf(b, "\tm := make(map[string]any, %d)\n", len(fields)+2)
	for _, f := range fields {
		field := "x." + goName(f.Name)
		switch {
		case f.Required:
			fmt.Fprintf(b, "\tm[%q] = %s\n", f.Key, g.enc(f.Type, field))
		case nilable(f.Type):
			fmt.Fprintf(b, "\tif %s != nil {\n\t\tm[%q] = %s\n\t}\n", field, f.Key, g.enc(f.Type, field))
		default:
			deref := "*" + field
			if f.Type.Kind == KStruct {
				deref = "(" + deref + ")"
			}
			fmt.Fprintf(b, "\tif %s != nil {\n\t\tm[%q] = %s\n\t}\n", field, f.Key, g.enc(f.Type, deref))
		}
	}
	b.WriteString("\treturn m\n}\n\n")
}

func flags(msg *Message) string {
	parts := []string{msg.Direction}
	if msg.Ephemeral {
		parts = append(parts, "ephemeral")
	}
	parts = append(parts, "area "+msg.Area)
	if msg.Capability != "" {
		parts = append(parts, "capability "+msg.Capability)
	}
	return strings.Join(parts, ", ")
}

func (g *goGen) messagesFile() string {
	var b strings.Builder
	header(&b)
	for _, msg := range g.m.Messages {
		gn := goName(msg.Name)
		comment(&b, "", fmt.Sprintf("%s is the message %s (%s).\n\n%s", gn, msg.Type, flags(msg), msg.Description))
		g.structDecl(&b, gn, msg.Fields)
		fmt.Fprintf(&b, "// MessageType returns %s.\nfunc (*%s) MessageType() MessageType { return Type%s }\n\n", msg.Type, gn, gn)
	}
	return b.String()
}

func (g *goGen) defsFile() string {
	var b strings.Builder
	header(&b)
	for _, d := range g.m.Defs {
		gn := goName(d.Name)
		comment(&b, "", fmt.Sprintf("%s is the def %s.\n\n%s", gn, d.Name.Pascal(), d.Description))
		g.structDecl(&b, gn, d.Fields)
	}
	for _, e := range g.m.Enums {
		gn := goName(e.Name)
		what := "the def " + e.Name.Pascal()
		if e.Inline {
			what = "an inline enum of " + e.File
		}
		comment(&b, "", fmt.Sprintf("%s is %s. Readers keep values they do not know.\n\n%s", gn, what, e.Description))
		goStringEnum(&b, gn, e.Values)
		fmt.Fprintf(&b, "// Known reports whether e is one of the values the schema lists.\nfunc (e %s) Known() bool {\n\tswitch e {\n\tcase ", gn)
		for i, v := range e.Values {
			if i > 0 {
				b.WriteString(", ")
			}
			b.WriteString(goConst(gn, v))
		}
		b.WriteString(":\n\t\treturn true\n\t}\n\treturn false\n}\n\n")
	}
	return b.String()
}

// goConst names the constant of value v of the string type gn (CalleeEngine).
func goConst(gn, v string) string { return gn + goName(splitWords(v)) }

// goStringEnum writes a string type named gn and one constant per value,
// named gn and the value (CalleeEngine).
func goStringEnum(b *strings.Builder, gn string, values []string) {
	fmt.Fprintf(b, "type %s string\n\nconst (\n", gn)
	for _, v := range values {
		fmt.Fprintf(b, "\t%s %s = %q\n", goConst(gn, v), gn, v)
	}
	b.WriteString(")\n\n")
}

func (g *goGen) rpcFile() string {
	var b strings.Builder
	header(&b)
	b.WriteString("// Names of the rpc methods (rpc/<method>.json).\nconst (\n")
	for _, mt := range g.m.Methods {
		fmt.Fprintf(&b, "\tMethod%s = %q\n", goName(mt.Name), mt.Method)
	}
	b.WriteString(")\n\n// RPCMethods lists the rpc methods of the schema.\nvar RPCMethods = []string{\n")
	for _, mt := range g.m.Methods {
		fmt.Fprintf(&b, "\tMethod%s,\n", goName(mt.Name))
	}
	b.WriteString("}\n\n")
	for _, mt := range g.m.Methods {
		n := goName(mt.Name)
		p, r := goName(mt.Params.Name), goName(mt.Result.Name)
		comment(&b, "", fmt.Sprintf("%s holds the params of the rpc method %s: %s\n\n%s", p, mt.Method, mt.Description, mt.Params.Description))
		g.structDecl(&b, p, mt.Params.Fields)
		comment(&b, "", fmt.Sprintf("%s holds the result of the rpc method %s.\n\n%s", r, mt.Method, mt.Result.Description))
		g.structDecl(&b, r, mt.Result.Fields)
		fmt.Fprintf(&b, "// RPC%s is the rpc method %s.\nvar RPC%s = RPCMethod[%s, %s]{name: Method%s}\n\n", n, mt.Method, n, p, r, n)
	}
	b.WriteString("// rpcByName are the rpc methods by name, for RPCMethodByName.\nvar rpcByName = map[string]AnyRPCMethod{\n")
	for _, mt := range g.m.Methods {
		fmt.Fprintf(&b, "\tMethod%s: RPC%s,\n", goName(mt.Name), goName(mt.Name))
	}
	b.WriteString("}\n")
	return b.String()
}

func (g *goGen) registryFile() string {
	var b strings.Builder
	header(&b)
	fmt.Fprintf(&b, "// Protocol line of the schema (koecode.asyncapi.yaml info.x-protocol-version).\nconst (\n\tProtocolVersion = %d\n\tMinProtocolVersion = %d\n)\n\n",
		g.m.ProtocolVersion, g.m.MinProtocolVersion)
	b.WriteString("// Message types of the schema.\nconst (\n")
	for _, msg := range g.m.Messages {
		fmt.Fprintf(&b, "\tType%s MessageType = %q\n", goName(msg.Name), msg.Type)
	}
	b.WriteString(")\n\nvar decoders = map[MessageType]func(*decoder, map[string]any) (Message, error){\n")
	for _, msg := range g.m.Messages {
		gn := goName(msg.Name)
		fmt.Fprintf(&b, "\tType%s: func(d *decoder, m map[string]any) (Message, error) {\n\t\tx := new(%s)\n\t\treturn x, x.decode(d, m)\n\t},\n", gn, gn)
	}
	b.WriteString("}\n\nvar messageInfos = map[MessageType]MessageInfo{\n")
	dirs := map[string]string{"s2c": "ServerToClient", "c2s": "ClientToServer", "both": "Both"}
	for _, msg := range g.m.Messages {
		gn := goName(msg.Name)
		capability := `""`
		if msg.Capability != "" {
			capability = goConst(g.types["Capability"], msg.Capability)
		}
		fmt.Fprintf(&b, "\tType%s: {Type: Type%s, Direction: %s, Kind: Kind%s, Ephemeral: %t, Area: %q, Capability: %s},\n",
			gn, gn, dirs[msg.Direction], goName(Name{msg.Kind}), msg.Ephemeral, msg.Area, capability)
	}
	b.WriteString("}\n")
	return b.String()
}

// methodsFile writes methods_gen.go: the metadata of every rpc method,
// which the engine's rpc registry enforces.
func (g *goGen) methodsFile() string {
	var b strings.Builder
	header(&b)
	for _, t := range methodMetaTypes {
		comment(&b, "", t.doc)
		goStringEnum(&b, t.name, t.values)
	}
	b.WriteString(`// MethodInfo is what the schema says about an rpc method beyond its params
// and result (rpc/<method>.json).
type MethodInfo struct {
	Name string
	// Auth lists the roles that may call the method (x-auth).
	Auth []Role
	// Callee serves the method (x-callee, engine by default).
	Callee Callee
	// Concurrency is how the engine runs it (x-concurrency, ordered by default).
	Concurrency Concurrency
	// Capability is the one a client must announce to call the method; ""
	// when it needs none.
	Capability Capability
}

// Allows reports whether role may call the method.
func (m MethodInfo) Allows(role Role) bool {
	for _, r := range m.Auth {
		if r == role {
			return true
		}
	}
	return false
}

// Methods holds the metadata of every rpc method, by name.
var Methods = map[string]MethodInfo{
`)
	for _, mt := range g.m.Methods {
		roles := make([]string, len(mt.Auth))
		for i, r := range mt.Auth {
			roles[i] = goConst("Role", r)
		}
		capability := `""`
		if mt.Capability != "" {
			capability = goConst(g.types["Capability"], mt.Capability)
		}
		fmt.Fprintf(&b, "\tMethod%s: {Name: Method%s, Auth: []Role{%s}, Callee: %s, Concurrency: %s, Capability: %s},\n",
			goName(mt.Name), goName(mt.Name), strings.Join(roles, ", "),
			goConst("Callee", mt.Callee), goConst("Concurrency", mt.Concurrency), capability)
	}
	b.WriteString(`}

// DeviceCapabilities is the device capability each device rpc (x-callee
// client) needs, by method (x-device-capability): the engine calls the
// method only on a client that announced it in hello.device_capabilities.
var DeviceCapabilities = map[string]DeviceCapability{
`)
	dt := g.types["DeviceCapability"]
	for _, mt := range g.m.Methods {
		if mt.DeviceCapability != "" {
			fmt.Fprintf(&b, "\tMethod%s: %s,\n", goName(mt.Name), goConst(dt, mt.DeviceCapability))
		}
	}
	b.WriteString("}\n")
	return b.String()
}
