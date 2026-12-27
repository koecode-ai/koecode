// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// The TypeScript generator writes ../protocol/clients/typescript/koewire/src/generated:
// one file per kind of content (messages, defs, enums, rpc, registry, texts).
// The hand-written runtime of the package (src/*.ts) provides KoeValue, the
// MessagePack and JSON codecs, the converters (C, struct, message,
// enumeration), Frame and the rpc and text helpers the generated code calls.
//
// Only erasable syntax is generated (no TS enum or namespace), so the package
// works with any bundler or by stripping the types. Every type has a value of
// the same name: its codec (SessionInfo.fromValue, ClientKind.MacApp…).

// tsRuntimeNames are the exported identifiers of the hand-written runtime and
// the fixed names the generator declares itself.
var tsRuntimeNames = []string{
	// value.ts, errors.ts
	"KoeValue", "KoeNil", "KoeBool", "KoeInt", "KoeDouble", "KoeStr", "KoeBin", "KoeArr", "KoeObj",
	"KoeWireError", "KoeWireErrorKind",
	// convert.ts
	"Unknown", "UnknownEnumValue", "Known", "BinForm", "KoeContext", "Conv", "Codec", "C", "Field",
	"EnumCodec",
	// frame.ts, call.ts
	"Direction", "MessageInfo", "UnknownMessage", "Frame", "DecodeResult", "RpcMethod", "AnyRpcMethod",
	"RpcRead", "RpcOutcome",
	// generated, fixed
	"MessageType", "Message", "KnownMessage", "RpcMethods", "Role", "Callee", "Concurrency",
	"CatalogTextArgument", "CatalogTextArgumentKind",
}

// tsShadowed are the global names of JavaScript and the TypeScript standard
// library. A generated type must not take one: its type and its codec would
// hide the standard one in every generated file and in the client code that
// imports it. Such a type gets the suffix "Message" (a message) or "Type" (a
// def or an enum), as in Kotlin: a def `Map` is MapType. The DOM's names
// (Text, Event…) are not reserved: the package's types are imported by name,
// never global, and the def Text keeps its name in every language.
var tsShadowed = map[string]bool{
	"AggregateError": true, "Array": true, "ArrayBuffer": true, "ArrayLike": true, "AsyncGenerator": true,
	"AsyncIterable": true, "AsyncIterator": true, "Atomics": true, "Awaited": true, "BigInt": true,
	"BigInt64Array": true, "BigUint64Array": true, "Boolean": true, "Capitalize": true,
	"ConstructorParameters": true, "DataView": true, "Date": true, "Error": true, "EvalError": true,
	"Exclude": true, "Extract": true, "FinalizationRegistry": true, "Float32Array": true,
	"Float64Array": true, "Function": true, "Generator": true, "Infinity": true, "InstanceType": true,
	"Int16Array": true, "Int32Array": true, "Int8Array": true, "Intl": true, "Iterable": true,
	"IterableIterator": true, "Iterator": true, "JSON": true, "Lowercase": true, "Map": true, "Math": true,
	"NaN": true, "NonNullable": true, "Number": true, "Object": true, "Omit": true, "Parameters": true,
	"Partial": true, "Pick": true, "Promise": true, "PromiseLike": true, "PropertyKey": true, "Proxy": true,
	"RangeError": true, "Readonly": true, "ReadonlyArray": true, "ReadonlyMap": true, "ReadonlySet": true,
	"Record": true, "ReferenceError": true, "Reflect": true, "RegExp": true, "Required": true,
	"ReturnType": true, "Set": true, "SharedArrayBuffer": true, "String": true, "Symbol": true,
	"SyntaxError": true, "TemplateStringsArray": true, "TextDecoder": true, "TextEncoder": true,
	"ThisType": true, "TypeError": true, "URIError": true, "Uint16Array": true, "Uint32Array": true,
	"Uint8Array": true, "Uint8ClampedArray": true, "Uncapitalize": true, "Uppercase": true,
	"WeakMap": true, "WeakRef": true, "WeakSet": true,
}

// tsEnumMembers are the members of every generated enum besides its values
// (see enumeration in convert.ts). The values are Pascal-cased, so they can
// only collide with these if the schema had a value spelt that way.
var tsEnumMembers = map[string]bool{"values": true, "isKnown": true, "of": true, "read": true, "write": true}

// tsMember spells a property: lowerCamel of the canonical words (sessionId,
// rpcResult). Keywords are valid property names in TypeScript.
func tsMember(n Name) string {
	if len(n) == 0 {
		return "_"
	}
	return n[0] + n[1:].Pascal()
}

var tsIdentRE = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)

// tsKey writes an object key: bare when it is an identifier.
func tsKey(s string) string {
	if tsIdentRE.MatchString(s) {
		return s
	}
	return tsQuote(s)
}

// tsQuote writes a string literal (JSON's, which is valid TypeScript; U+2028
// and U+2029 are escaped).
func tsQuote(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(s); err != nil {
		panic(err)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

type tsGen struct{ namer }

// tsModule is a generated file: its imports (module → names) and its body.
type tsModule struct {
	name    string // messages, defs…
	imports map[string]map[string]bool
	body    strings.Builder
}

func newTSModule(name string) *tsModule {
	return &tsModule{name: name, imports: map[string]map[string]bool{}}
}

// use records that the file uses name from module ("../convert", "./defs");
// a name that is only a type is written "type X".
func (f *tsModule) use(module, name string) {
	if module == "./"+f.name {
		return
	}
	if f.imports[module] == nil {
		f.imports[module] = map[string]bool{}
	}
	f.imports[module][name] = true
}

func (f *tsModule) String() string {
	var b strings.Builder
	generatedHeader(&b, spdxSchema)
	mods := make([]string, 0, len(f.imports))
	for m := range f.imports {
		mods = append(mods, m)
	}
	sort.Strings(mods)
	for _, m := range mods {
		names := make([]string, 0, len(f.imports[m]))
		for n := range f.imports[m] {
			names = append(names, n)
		}
		sort.Slice(names, func(i, j int) bool {
			return strings.TrimPrefix(names[i], "type ") < strings.TrimPrefix(names[j], "type ")
		})
		fmt.Fprintf(&b, "import { %s } from %s;\n", strings.Join(names, ", "), tsQuote(m))
	}
	if len(mods) > 0 {
		b.WriteString("\n")
	}
	b.WriteString(f.body.String())
	return trimFile(&b)
}

// newTSGen names every type in TypeScript; collisions are left in err.
func newTSGen(m *Model) *tsGen {
	g := &tsGen{newNamer(m, "TypeScript", "TypeScript identifier", tsRuntimeNames)}
	g.claim(catalogTextName, textsFile)
	g.declareNames()
	return g
}

func generateTypeScript(m *Model) (output, error) {
	g := newTSGen(m)
	if err := g.failed("TypeScript names"); err != nil {
		return output{}, err
	}
	dir := typeScriptDir
	files := map[string][]byte{
		dir + "/messages.ts": []byte(g.messagesFile().String()),
		dir + "/defs.ts":     []byte(g.defsFile().String()),
		dir + "/enums.ts":    []byte(g.enumsFile().String()),
		dir + "/rpc.ts":      []byte(g.rpcFile().String()),
		dir + "/registry.ts": []byte(g.registryFile().String()),
	}
	f, err := g.textsFile()
	if err != nil {
		return output{}, err
	}
	files[dir+"/texts.ts"] = []byte(f.String())
	return output{files: files, owned: []string{dir + "/*.ts"}}, nil
}

func (g *tsGen) declareNames() {
	cases := map[string]string{}
	g.namer.declareNames(nameRules{
		typeName: func(n Name, suffix string) string {
			s := n.Pascal()
			if tsShadowed[s] {
				s += suffix
			}
			return s
		},
		member: tsMember,
		reserved: func(fn string, isMessage bool) bool {
			// A message's `type` is its discriminant.
			return isMessage && fn == "type"
		},
		message: func(msg *Message) {
			c := msg.Name.Pascal()
			if tsEnumMembers[c] || cases[c] != "" {
				g.errorf("%s: MessageType.%s is taken", msg.File, c)
			}
			cases[c] = msg.File
		},
		method: func(mt *Method) {
			if tsEnumMembers[mt.Name.Pascal()] {
				g.errorf("%s: RpcMethods.%s is taken", mt.File, mt.Name.Pascal())
			}
		},
		enum: func(e *Enum, tn string) {
			seen := map[string]bool{}
			for _, v := range e.Values {
				c := splitWords(v).Pascal()
				if c == "" || tsEnumMembers[c] || seen[c] {
					g.errorf("%s: enum value %s: TypeScript constant %s is taken in %s", e.File, v, c, tn)
				}
				seen[c] = true
			}
		},
	})
}

// fileOf is the generated file that declares the type with canonical name n.
func (g *tsGen) fileOf(n string) string {
	for _, msg := range g.m.Messages {
		if msg.Name.Pascal() == n {
			return "messages"
		}
	}
	for _, d := range g.m.Defs {
		if d.Name.Pascal() == n {
			return "defs"
		}
	}
	for _, e := range g.m.Enums {
		if e.Name.Pascal() == n {
			return "enums"
		}
	}
	return "rpc"
}

// ref names the generated type t.Ref in file f, importing it.
func (g *tsGen) ref(f *tsModule, canonical string) string {
	tn := g.types[canonical]
	f.use("./"+g.fileOf(canonical), tn)
	return tn
}

// typeName is the TypeScript type of a value of t.
func (g *tsGen) typeName(f *tsModule, t *Type) string {
	return spelling{
		prims: map[Kind]string{KString: "string", KInt: "number", KBool: "boolean", KBytes: "Uint8Array"},
		array: func(_ *Type, e string) string {
			if tsIdentRE.MatchString(e) {
				return "readonly " + e + "[]"
			}
			return "ReadonlyArray<" + e + ">"
		},
		dict: wrap("ReadonlyMap<string, ", ">"),
		other: func(t *Type) string {
			if t.Kind == KAny {
				f.use("../value", "KoeValue")
				return "KoeValue"
			}
			return g.ref(f, t.Ref)
		},
	}.of(t)
}

// conv is the converter of a value of t: C.string…, or a generated codec.
func (g *tsGen) conv(f *tsModule, t *Type) string {
	if t.Kind != KStruct && t.Kind != KEnum {
		f.use("../convert", "C")
	}
	return spelling{
		prims: map[Kind]string{KString: "C.string", KInt: "C.int", KBool: "C.bool", KBytes: "C.bytes", KAny: "C.any"},
		array: wrap("C.array(", ")"),
		dict:  wrap("C.map(", ")"),
		other: func(t *Type) string { return g.ref(f, t.Ref) },
	}.of(t)
}

// structDecl writes the interface of a message, def or rpc params/result and
// its codec, a constant of the same name. A message (wireType set) has its
// `type` as the first property.
func (g *tsGen) structDecl(f *tsModule, tn, wireType string, fields []*Field) {
	b := &f.body
	if wireType == "" && len(fields) == 0 {
		fmt.Fprintf(b, "export interface %s {}\n\n", tn)
	} else {
		fmt.Fprintf(b, "export interface %s {\n", tn)
		if wireType != "" {
			fmt.Fprintf(b, "  readonly type: %s;\n", tsQuote(wireType))
		}
		for _, fl := range fields {
			blockDoc(b, "  ", fieldDoc(fl))
			opt := ""
			if !fl.Required {
				opt = "?"
			}
			fmt.Fprintf(b, "  readonly %s%s: %s;\n", tsMember(fl.Name), opt, g.typeName(f, fl.Type))
		}
		b.WriteString("}\n\n")
	}

	f.use("../convert", "type Codec")
	fmt.Fprintf(b, "/** Reads and writes {@link %s}. */\n", tn)
	if wireType != "" {
		f.use("../convert", "message")
		fmt.Fprintf(b, "export const %s: Codec<%s> = message<%s>(%s, () => [", tn, tn, tn, tsQuote(wireType))
	} else {
		f.use("../convert", "struct")
		fmt.Fprintf(b, "export const %s: Codec<%s> = struct<%s>(() => [", tn, tn, tn)
	}
	if len(fields) == 0 {
		b.WriteString("]);\n\n")
		return
	}
	b.WriteString("\n")
	for _, fl := range fields {
		fmt.Fprintf(b, "  [%s, %s, %t, %s],\n", tsQuote(fl.Key), tsQuote(tsMember(fl.Name)), fl.Required, g.conv(f, fl.Type))
	}
	b.WriteString("]);\n\n")
}

func (g *tsGen) messagesFile() *tsModule {
	f := newTSModule("messages")
	for _, msg := range g.m.Messages {
		blockDoc(&f.body, "", fmt.Sprintf("The message `%s` (%s).\n\n%s", msg.Type, flags(msg), msg.Description))
		g.structDecl(f, g.types[msg.Name.Pascal()], msg.Type, msg.Fields)
	}
	return f
}

func (g *tsGen) defsFile() *tsModule {
	f := newTSModule("defs")
	for _, d := range g.m.Defs {
		blockDoc(&f.body, "", fmt.Sprintf("The def %s.\n\n%s", d.Name.Pascal(), d.Description))
		g.structDecl(f, g.types[d.Name.Pascal()], "", d.Fields)
	}
	return f
}

// enumDecl writes a string enum: the union of its values and an unknown
// value, and a constant of the same name with one member per value (Pascal
// case) and the enum's codec.
func enumDecl(f *tsModule, tn string, values []string) {
	b := &f.body
	f.use("../convert", "type UnknownEnumValue")
	f.use("../convert", "enumeration")
	fmt.Fprintf(b, "export type %s =\n", tn)
	for _, v := range values {
		fmt.Fprintf(b, "  | %s\n", tsQuote(v))
	}
	fmt.Fprintf(b, "  | UnknownEnumValue<%s>;\n\n", tsQuote(tn))
	fmt.Fprintf(b, "/** The values of {@link %s}, its codec, and one constant per value. */\n", tn)
	fmt.Fprintf(b, "export const %s = enumeration<%s>()(\n  [\n", tn, tn)
	for _, v := range values {
		fmt.Fprintf(b, "    %s,\n", tsQuote(v))
	}
	b.WriteString("  ],\n  {\n")
	for _, v := range values {
		fmt.Fprintf(b, "    %s: %s,\n", tsKey(splitWords(v).Pascal()), tsQuote(v))
	}
	b.WriteString("  },\n);\n\n")
}

func (g *tsGen) enumsFile() *tsModule {
	f := newTSModule("enums")
	for _, e := range g.m.Enums {
		tn := g.types[e.Name.Pascal()]
		what := "The def " + e.Name.Pascal()
		if e.Inline {
			what = "An inline enum of " + e.File
		}
		blockDoc(&f.body, "", fmt.Sprintf("%s. A value this version does not know is kept as it came (an `UnknownEnumValue`).\n\n%s", what, e.Description))
		enumDecl(f, tn, e.Values)
	}
	return f
}

// tsStringUnion writes `export type Name = "a" | "b";` and its list.
func tsStringUnion(b *strings.Builder, doc, tn, list string, values []string) {
	blockDoc(b, "", doc)
	quoted := make([]string, len(values))
	for i, v := range values {
		quoted[i] = tsQuote(v)
	}
	fmt.Fprintf(b, "export type %s = %s;\n\n", tn, strings.Join(quoted, " | "))
	fmt.Fprintf(b, "/** Every {@link %s}, in documentation order. */\n", tn)
	fmt.Fprintf(b, "export const %s: readonly %s[] = [%s];\n\n", list, tn, strings.Join(quoted, ", "))
}

func (g *tsGen) rpcFile() *tsModule {
	f := newTSModule("rpc")
	b := &f.body
	tsStringUnion(b, "Who may call an rpc method (`x-auth`): the role of the connection.", "Role", "roles", authRoles)
	tsStringUnion(b, "Who serves an rpc method (`x-callee`): the engine, or a client (device rpc).", "Callee", "callees", callees)
	tsStringUnion(b, "How the engine runs an rpc method (`x-concurrency`).", "Concurrency", "concurrencies", concurrencies)
	for _, mt := range g.m.Methods {
		blockDoc(b, "", fmt.Sprintf("The params of the rpc method `%s`.\n\n%s", mt.Method, mt.Params.Description))
		g.structDecl(f, g.types[mt.Params.Name.Pascal()], "", mt.Params.Fields)
		blockDoc(b, "", fmt.Sprintf("The result of the rpc method `%s`.\n\n%s", mt.Method, mt.Result.Description))
		g.structDecl(f, g.types[mt.Result.Name.Pascal()], "", mt.Result.Fields)
	}

	f.use("../call", "rpcMethod")
	f.use("../call", "type AnyRpcMethod")
	b.WriteString("/**\n * The rpc methods of the schema (rpc/<method>.json), with their metadata and\n")
	b.WriteString(" * typed params and result. Call one with\n")
	b.WriteString(" * `rpcCall(id, RpcMethods.EngineInfo, params)` and read its answer with\n")
	b.WriteString(" * `rpcOutcome(rpcResult, RpcMethods.EngineInfo)`.\n */\n")
	b.WriteString("export const RpcMethods = {\n")
	for _, mt := range g.m.Methods {
		p := g.types[mt.Params.Name.Pascal()]
		r := g.types[mt.Result.Name.Pascal()]
		blockDoc(b, "  ", fmt.Sprintf("`%s`: %s", mt.Method, mt.Description))
		fmt.Fprintf(b, "  %s: rpcMethod<%s, %s>({\n", mt.Name.Pascal(), p, r)
		fmt.Fprintf(b, "    name: %s,\n", tsQuote(mt.Method))
		auth := make([]string, len(mt.Auth))
		for i, a := range mt.Auth {
			auth[i] = tsQuote(a)
		}
		fmt.Fprintf(b, "    auth: [%s],\n", strings.Join(auth, ", "))
		fmt.Fprintf(b, "    callee: %s,\n", tsQuote(mt.Callee))
		fmt.Fprintf(b, "    concurrency: %s,\n", tsQuote(mt.Concurrency))
		if mt.Capability != "" {
			fmt.Fprintf(b, "    capability: %s,\n", tsQuote(mt.Capability))
		}
		fmt.Fprintf(b, "    params: %s,\n    result: %s,\n  }),\n", p, r)
	}
	b.WriteString("} as const;\n\n")
	b.WriteString("/** Every rpc method, by wire name. */\n")
	b.WriteString("export const rpcMethodList: readonly AnyRpcMethod[] = [\n")
	for _, mt := range g.m.Methods {
		fmt.Fprintf(b, "  RpcMethods.%s,\n", mt.Name.Pascal())
	}
	b.WriteString("];\n\n")
	b.WriteString("/** The wire names of every rpc method. */\n")
	b.WriteString("export const rpcMethodNames: readonly string[] = rpcMethodList.map((m) => m.name);\n\n")
	b.WriteString("const rpcMethodsByName: ReadonlyMap<string, AnyRpcMethod> = new Map(rpcMethodList.map((m) => [m.name, m]));\n\n")
	b.WriteString("/** The rpc method with this wire name, or undefined when the schema has none. */\n")
	b.WriteString("export function rpcMethodByName(name: string): AnyRpcMethod | undefined {\n")
	b.WriteString("  return rpcMethodsByName.get(name);\n}\n")
	return f
}

func (g *tsGen) registryFile() *tsModule {
	f := newTSModule("registry")
	b := &f.body
	b.WriteString("/** Protocol line of the schema (koecode.asyncapi.yaml info.x-protocol-version). */\n")
	fmt.Fprintf(b, "export const PROTOCOL_VERSION = %d;\n\n", g.m.ProtocolVersion)
	b.WriteString("/** Oldest protocol line this schema still speaks. */\n")
	fmt.Fprintf(b, "export const MIN_PROTOCOL_VERSION = %d;\n\n", g.m.MinProtocolVersion)

	var values []string
	for _, msg := range g.m.Messages {
		values = append(values, msg.Type)
	}
	b.WriteString("/** The value of a frame's `type`. A type this version does not know is kept as it came. */\n")
	enumDecl(f, "MessageType", values)

	f.use("../frame", "type UnknownMessage")
	b.WriteString("/** A message of the catalog, discriminated by its `type`. */\n")
	b.WriteString("export type KnownMessage =\n")
	for _, msg := range g.m.Messages {
		fmt.Fprintf(b, "  | %s\n", g.ref(f, msg.Name.Pascal()))
	}
	b.WriteString(";\n\n")
	b.WriteString("/**\n * A message of a frame: one of the catalog, or an {@link UnknownMessage} (a type\n")
	b.WriteString(" * this version does not know, or one that failed to read; see `Frame.decodeError`).\n */\n")
	b.WriteString("export type Message = KnownMessage | UnknownMessage;\n\n")

	f.use("../frame", "type MessageInfo")
	b.WriteString("const messageInfos: ReadonlyMap<string, MessageInfo> = new Map<string, MessageInfo>([\n")
	for _, msg := range g.m.Messages {
		capability := ""
		if msg.Capability != "" {
			capability = ", capability: " + tsQuote(msg.Capability)
		}
		fmt.Fprintf(b, "  [%s, { direction: %s, ephemeral: %t, area: %s%s }],\n",
			tsQuote(msg.Type), tsQuote(msg.Direction), msg.Ephemeral, tsQuote(msg.Area), capability)
	}
	b.WriteString("]);\n\n")
	b.WriteString("/** The catalog entry of a frame type; undefined when this version does not know it. */\n")
	b.WriteString("export function messageInfo(type: string): MessageInfo | undefined {\n  return messageInfos.get(type);\n}\n\n")

	f.use("../convert", "type Codec")
	b.WriteString("const messageCodecs: ReadonlyMap<string, Codec<KnownMessage>> = new Map<string, Codec<KnownMessage>>([\n")
	for _, msg := range g.m.Messages {
		fmt.Fprintf(b, "  [%s, %s],\n", tsQuote(msg.Type), g.ref(f, msg.Name.Pascal()))
	}
	b.WriteString("]);\n\n")
	b.WriteString("/** The codec of the messages of a frame type; undefined when this version does not know it. */\n")
	b.WriteString("export function messageCodec(type: string): Codec<KnownMessage> | undefined {\n  return messageCodecs.get(type);\n}\n")
	return f
}
