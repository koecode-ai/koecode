// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"fmt"
	"strings"
)

// The Swift generator writes ../protocol/clients/swift/KoeWire/Sources/KoeWire/Generated.
// The hand-written runtime next to it (Sources/KoeWire/Runtime) provides
// KoeValue, the MessagePack and JSON codecs, Frame and the converters (KC.*)
// the generated code calls.

// swiftRuntimeNames are the top-level identifiers of the hand-written runtime.
var swiftRuntimeNames = []string{
	"KoeValue", "KoeWireError", "KoeValueConvertible", "KoeMessage", "KoeReader", "KoeContext",
	"KoeConv", "KC", "KoeFieldsReadable", "KoeJSON", "MessagePackReader", "MessagePackWriter",
	"Frame", "Message", "MessageType", "MessageInfo", "Direction", "KoeProtocol", "RPCMethod", "RPCMethods",
}

// swiftShadowed are the Swift, Foundation and SwiftUI type names a generated
// type must not take: a client that imports both modules could not name them
// (the apps' views import SwiftUI and KoeWire). Such a type gets the suffix
// "Message" (a message) or "Type" (a def or an enum): the message `error` is
// ErrorMessage, the def `Text` is TextType.
var swiftShadowed = map[string]bool{
	"Error": true, "Result": true, "Never": true, "Any": true, "Type": true, "Protocol": true,
	"Optional": true, "String": true, "Int": true, "Bool": true, "Double": true, "Float": true,
	"Array": true, "Dictionary": true, "Set": true, "Character": true, "Codable": true,
	"Encoder": true, "Decoder": true, "Equatable": true, "Hashable": true, "Sendable": true,
	"Data": true, "Date": true, "URL": true, "UUID": true, "Notification": true, "Operation": true,
	"Process": true, "Thread": true, "Timer": true, "Bundle": true, "Locale": true, "Calendar": true,
	"Progress": true, "Measurement": true, "Host": true, "Stream": true, "Port": true,
	"Text": true, "Task": true,
}

// swiftKeywords are escaped with backticks when used as a member name.
var swiftKeywords = map[string]bool{
	"associatedtype": true, "class": true, "deinit": true, "enum": true, "extension": true,
	"fileprivate": true, "func": true, "import": true, "init": true, "inout": true, "internal": true,
	"let": true, "open": true, "operator": true, "private": true, "precedencegroup": true,
	"protocol": true, "public": true, "rethrows": true, "static": true, "struct": true,
	"subscript": true, "typealias": true, "var": true, "break": true, "case": true, "catch": true,
	"continue": true, "default": true, "defer": true, "do": true, "else": true, "fallthrough": true,
	"for": true, "guard": true, "if": true, "in": true, "repeat": true, "return": true, "throw": true,
	"switch": true, "where": true, "while": true, "as": true, "false": true, "is": true, "nil": true,
	"self": true, "Self": true, "super": true, "throws": true, "true": true, "try": true, "Any": true,
	"Type": true, "await": true, "async": true,
}

// swiftTypeName spells a type: initialisms in capitals (RPCResult, SessionID).
func swiftTypeName(n Name) string { return goName(n) }

// swiftMember spells a property or case: lowerCamel with initialisms in
// capitals after the first word (sessionID, rpcResult), keywords escaped.
func swiftMember(n Name) string {
	if len(n) == 0 {
		return "_"
	}
	s := n[0] + goName(n[1:])
	if swiftKeywords[s] {
		return "`" + s + "`"
	}
	return s
}

// swiftInitParam spells a field's parameter of the memberwise init and the
// name the body reads it by. A parameter named `self` would shadow the
// instance in the body (self.x = x reads the parameter's x), so that field
// keeps the label self, which needs no backticks there, and a local name.
func swiftInitParam(n Name) (param, local string) {
	m := swiftMember(n)
	if m == "`self`" {
		return "self self_", "self_"
	}
	return m, m
}

// swiftDot spells a member after a dot (`.default`), where only a few
// keywords still need backticks.
func swiftDot(n Name) string {
	s := strings.Trim(swiftMember(n), "`")
	switch s {
	case "self", "Self", "init", "Type", "Protocol":
		return "`" + s + "`"
	}
	return s
}

type swiftGen struct{ namer }

// newSwiftGen names every type in Swift; collisions are left in err.
func newSwiftGen(m *Model) *swiftGen {
	g := &swiftGen{newNamer(m, "Swift", "Swift type", swiftRuntimeNames)}
	g.claim(catalogTextName, textsFile)
	g.declareNames()
	return g
}

func generateSwift(m *Model) (output, error) {
	g := newSwiftGen(m)
	if err := g.failed("Swift names"); err != nil {
		return output{}, err
	}
	files := map[string][]byte{
		swiftDir + "/Messages.swift": []byte(g.messagesFile()),
		swiftDir + "/Defs.swift":     []byte(g.defsFile()),
		swiftDir + "/Enums.swift":    []byte(g.enumsFile()),
		swiftDir + "/RPC.swift":      []byte(g.rpcFile()),
		swiftDir + "/Registry.swift": []byte(g.registryFile()),
	}
	src, err := g.textsFile()
	if err != nil {
		return output{}, err
	}
	files[swiftDir+"/Texts.swift"] = []byte(src)
	return output{files: files, owned: []string{swiftDir + "/*.swift"}}, nil
}

// Members every generated struct (or message) declares besides its fields.
var (
	swiftStructMembers  = map[string]bool{"toValue": true, "CodingKeys": true}
	swiftMessageMembers = map[string]bool{"messageType": true, "asMessage": true}
)

func (g *swiftGen) declareNames() {
	cases := map[string]string{}
	g.namer.declareNames(nameRules{
		typeName: func(n Name, suffix string) string {
			s := swiftTypeName(n)
			if swiftShadowed[s] {
				s += suffix
			}
			return s
		},
		member: func(n Name) string { return strings.Trim(swiftMember(n), "`") },
		reserved: func(fn string, isMessage bool) bool {
			return swiftStructMembers[fn] || (isMessage && swiftMessageMembers[fn])
		},
		field: func(file, fn string, f *Field, fields []*Field) {
			if fn == "value" && len(fields) == 1 && f.Type.Kind == KAny {
				g.errorf("%s: field %s: its memberwise init would clash with init(value:)", file, f.Key)
			}
		},
		message: func(msg *Message) {
			c := swiftDot(msg.Name)
			if c == "unknown" || cases[c] != "" {
				g.errorf("%s: message case %s is taken", msg.File, c)
			}
			cases[c] = msg.File
		},
		enum: func(e *Enum, sn string) {
			seen := map[string]bool{}
			for _, v := range e.Values {
				c := swiftDot(enumCaseName(v))
				if c == "unknown" || c == "rawValue" || c == "isKnown" || c == "knownCases" || seen[c] {
					g.errorf("%s: enum value %s: Swift case %s is taken in %s", e.File, v, c, sn)
				}
				seen[c] = true
			}
		},
	})
}

func (g *swiftGen) typeName(t *Type) string {
	return spelling{
		prims: map[Kind]string{KString: "String", KInt: "Int64", KBool: "Bool", KBytes: "Data", KAny: "KoeValue"},
		array: wrap("[", "]"),
		dict:  wrap("[String: ", "]"),
		other: func(t *Type) string { return g.types[t.Ref] },
	}.of(t)
}

// conv is the converter (Runtime/Convert.swift) that reads a value of type t.
func (g *swiftGen) conv(t *Type) string {
	return kcConv(func(t *Type) string {
		if t.Kind == KEnum {
			return "KC.enumeration(" + g.typeName(t) + ".self)"
		}
		return "KC.object(" + g.typeName(t) + ".self)"
	}).of(t)
}

// swiftEnc turns a value into a KoeValue.
var swiftEnc = valueEnc{
	ctor: map[Kind]string{KString: "KoeValue.string", KInt: "KoeValue.int", KBool: "KoeValue.bool",
		KBytes: "KoeValue.binary", KArray: "KoeValue.array", KMap: "KoeValue.map"},
	lambda: func(bool, int) (string, string) { return " ", "$0" },
}

func swiftDoc(b *strings.Builder, indent, text string) { docLines(b, indent, "///", text) }

func swiftHeader(b *strings.Builder) {
	generatedHeader(b, spdxSchema)
	b.WriteString("import Foundation\n\n")
}

// structDecl writes a struct with its memberwise init, CodingKeys (for JSON
// through Codable), init(value:) and toValue(). proto is the last
// conformance (KoeMessage or KoeValueConvertible); body is written inside the struct.
func (g *swiftGen) structDecl(b *strings.Builder, sn string, fields []*Field, proto, body string) {
	fmt.Fprintf(b, "public struct %s: Sendable, Equatable, Codable, %s {\n", sn, proto)
	for _, f := range fields {
		swiftDoc(b, "    ", fieldDoc(f))
		opt := ""
		if !f.Required {
			opt = "?"
		}
		fmt.Fprintf(b, "    public var %s: %s%s\n\n", swiftMember(f.Name), g.typeName(f.Type), opt)
	}
	b.WriteString(body)

	// Memberwise init: optionals default to nil.
	var params []string
	for _, f := range fields {
		param, _ := swiftInitParam(f.Name)
		p := fmt.Sprintf("%s: %s", param, g.typeName(f.Type))
		if !f.Required {
			p += "? = nil"
		}
		params = append(params, p)
	}
	if len(params) > 3 {
		fmt.Fprintf(b, "    public init(\n        %s\n    ) {\n", strings.Join(params, ",\n        "))
	} else {
		fmt.Fprintf(b, "    public init(%s) {\n", strings.Join(params, ", "))
	}
	for _, f := range fields {
		_, local := swiftInitParam(f.Name)
		fmt.Fprintf(b, "        self.%s = %s\n", swiftMember(f.Name), local)
	}
	b.WriteString("    }\n\n")

	b.WriteString("    public init(value: KoeValue) throws {\n")
	b.WriteString("        try self.init(reader: KoeReader(value, KoeContext(path: \"\", json: false)))\n    }\n\n")

	b.WriteString("    public func toValue() -> KoeValue {\n")
	if len(fields) == 0 {
		b.WriteString("        .map([:])\n    }\n")
	} else {
		b.WriteString("        var m = [String: KoeValue]()\n")
		for _, f := range fields {
			n := swiftMember(f.Name)
			if f.Required {
				fmt.Fprintf(b, "        m[%q] = %s\n", f.Key, swiftEnc.enc(f.Type, "self."+n, 0))
			} else {
				fmt.Fprintf(b, "        if let v = self.%s { m[%q] = %s }\n", n, f.Key, swiftEnc.enc(f.Type, "v", 0))
			}
		}
		b.WriteString("        return .map(m)\n    }\n")
	}

	if len(fields) > 0 {
		b.WriteString("\n    enum CodingKeys: String, CodingKey {\n")
		for _, f := range fields {
			fmt.Fprintf(b, "        case %s = %q\n", swiftMember(f.Name), f.Key)
		}
		b.WriteString("    }\n")
	}
	b.WriteString("}\n\n")

	fmt.Fprintf(b, "extension %s: KoeFieldsReadable {\n    init(reader: KoeReader) throws {\n", sn)
	for _, f := range fields {
		fn := "opt"
		if f.Required {
			fn = "req"
		}
		fmt.Fprintf(b, "        self.%s = try reader.%s(%q, %s)\n", swiftMember(f.Name), fn, f.Key, g.conv(f.Type))
	}
	b.WriteString("    }\n}\n\n")
}

var swiftDirections = map[string]string{"s2c": "serverToClient", "c2s": "clientToServer", "both": "both"}

func (g *swiftGen) messagesFile() string {
	var b strings.Builder
	swiftHeader(&b)
	for _, msg := range g.m.Messages {
		sn := g.types[msg.Name.Pascal()]
		swiftDoc(&b, "", fmt.Sprintf("The message `%s` (%s).\n\n%s", msg.Type, flags(msg), msg.Description))
		c := swiftMember(msg.Name)
		body := fmt.Sprintf("    public static let messageType: MessageType = .%s\n\n    public var asMessage: Message { .%s(self) }\n\n", c, c)
		g.structDecl(&b, sn, msg.Fields, "KoeMessage", body)
	}
	return trimFile(&b)
}

func (g *swiftGen) defsFile() string {
	var b strings.Builder
	swiftHeader(&b)
	for _, d := range g.m.Defs {
		swiftDoc(&b, "", fmt.Sprintf("The def %s.\n\n%s", d.Name.Pascal(), d.Description))
		g.structDecl(&b, g.types[d.Name.Pascal()], d.Fields, "KoeValueConvertible", "")
	}
	return trimFile(&b)
}

func (g *swiftGen) enumsFile() string {
	var b strings.Builder
	swiftHeader(&b)
	for _, e := range g.m.Enums {
		sn := g.types[e.Name.Pascal()]
		what := "The def " + e.Name.Pascal()
		if e.Inline {
			what = "An inline enum of " + e.File
		}
		swiftDoc(&b, "", fmt.Sprintf("%s. A value this version does not know is kept as `.unknown`.\n\n%s", what, e.Description))
		names := make([]Name, len(e.Values))
		for i, v := range e.Values {
			names[i] = enumCaseName(v)
		}
		swiftStringEnum(&b, sn, "Sendable, Hashable, Codable, RawRepresentable, CustomStringConvertible",
			names, e.Values, "The values the schema lists.", false)
		b.WriteString("    /// Whether the value is one the schema lists.\n    public var isKnown: Bool {\n")
		b.WriteString("        if case .unknown = self { return false }\n        return true\n    }\n\n")
		b.WriteString("    public var description: String { rawValue }\n\n")
		b.WriteString("    public init(from decoder: Decoder) throws {\n")
		b.WriteString("        self.init(rawValue: try decoder.singleValueContainer().decode(String.self))\n    }\n\n")
		b.WriteString("    public func encode(to encoder: Encoder) throws {\n")
		b.WriteString("        var c = encoder.singleValueContainer()\n        try c.encode(rawValue)\n    }\n}\n\n")
	}
	return trimFile(&b)
}

// swiftStringEnum opens an enum sn of string values that keeps a value it
// does not know as `.unknown(String)`: one case per value (spelt from its
// name), knownCases (documented knownDoc, one per line when multiline),
// init(rawValue:) and rawValue. The caller writes the rest of the enum and
// closes it.
func swiftStringEnum(b *strings.Builder, sn, conformances string, names []Name, values []string, knownDoc string, multiline bool) {
	fmt.Fprintf(b, "public enum %s: %s {\n", sn, conformances)
	dots := make([]string, len(names))
	for i, n := range names {
		fmt.Fprintf(b, "    case %s\n", swiftMember(n))
		dots[i] = "." + swiftDot(n)
	}
	b.WriteString("    case unknown(String)\n\n")
	fmt.Fprintf(b, "    /// %s\n    public static let knownCases: [%s] = [", knownDoc, sn)
	if multiline {
		b.WriteString("\n")
		for _, d := range dots {
			fmt.Fprintf(b, "        %s,\n", d)
		}
		b.WriteString("    ]\n\n")
	} else {
		b.WriteString(strings.Join(dots, ", ") + "]\n\n")
	}
	b.WriteString("    public init(rawValue: String) {\n        switch rawValue {\n")
	for i, v := range values {
		fmt.Fprintf(b, "        case %q: self = %s\n", v, dots[i])
	}
	b.WriteString("        default: self = .unknown(rawValue)\n        }\n    }\n\n")
	b.WriteString("    public var rawValue: String {\n        switch self {\n")
	for i, v := range values {
		fmt.Fprintf(b, "        case %s: return %q\n", dots[i], v)
	}
	b.WriteString("        case .unknown(let raw): return raw\n        }\n    }\n\n")
}

func (g *swiftGen) rpcFile() string {
	var b strings.Builder
	swiftHeader(&b)
	b.WriteString("/// The rpc methods of the schema (rpc/<method>.json). Call one with\n")
	b.WriteString("/// `RPC(id:_:params:)` and read its answer with `RPCResult.result(_:)`.\n")
	b.WriteString("public enum RPCMethods {\n    /// The wire names of every method.\n    public static let all: [String] = [\n")
	for _, mt := range g.m.Methods {
		fmt.Fprintf(&b, "        %q,\n", mt.Method)
	}
	b.WriteString("    ]\n")
	for _, mt := range g.m.Methods {
		b.WriteString("\n")
		swiftDoc(&b, "    ", fmt.Sprintf("`%s`: %s", mt.Method, mt.Description))
		fmt.Fprintf(&b, "    public enum %s: RPCMethod {\n", swiftTypeName(mt.Name))
		fmt.Fprintf(&b, "        public typealias Params = %s\n", g.types[mt.Params.Name.Pascal()])
		fmt.Fprintf(&b, "        public typealias Result = %s\n", g.types[mt.Result.Name.Pascal()])
		fmt.Fprintf(&b, "        public static let name = %q\n    }\n", mt.Method)
	}
	b.WriteString("}\n\n")
	for _, mt := range g.m.Methods {
		swiftDoc(&b, "", fmt.Sprintf("The params of the rpc method `%s`.\n\n%s", mt.Method, mt.Params.Description))
		g.structDecl(&b, g.types[mt.Params.Name.Pascal()], mt.Params.Fields, "KoeValueConvertible", "")
		swiftDoc(&b, "", fmt.Sprintf("The result of the rpc method `%s`.\n\n%s", mt.Method, mt.Result.Description))
		g.structDecl(&b, g.types[mt.Result.Name.Pascal()], mt.Result.Fields, "KoeValueConvertible", "")
	}
	return trimFile(&b)
}

func (g *swiftGen) registryFile() string {
	var b strings.Builder
	swiftHeader(&b)
	fmt.Fprintf(&b, "extension KoeProtocol {\n    /// Protocol line of the schema (koecode.asyncapi.yaml info.x-protocol-version).\n")
	fmt.Fprintf(&b, "    public static let version = %d\n    /// Oldest protocol line this schema still speaks.\n    public static let minVersion = %d\n}\n\n",
		g.m.ProtocolVersion, g.m.MinProtocolVersion)

	b.WriteString("/// The value of a frame's `type`. A type this version does not know is\n/// `.unknown`.\n")
	names := make([]Name, len(g.m.Messages))
	types := make([]string, len(g.m.Messages))
	for i, msg := range g.m.Messages {
		names[i], types[i] = msg.Name, msg.Type
	}
	swiftStringEnum(&b, "MessageType", "Sendable, Hashable, RawRepresentable, CustomStringConvertible",
		names, types, "The message types of the schema.", true)
	b.WriteString("    public var description: String { rawValue }\n\n")
	b.WriteString("    /// The catalog entry of the type; nil when unknown.\n    public var info: MessageInfo? {\n        switch self {\n")
	capType := g.types["Capability"]
	for _, msg := range g.m.Messages {
		capability := "nil"
		if msg.Capability != "" {
			capability = capType + "." + swiftDot(splitWords(msg.Capability))
		}
		fmt.Fprintf(&b, "        case .%s:\n            return MessageInfo(direction: .%s, ephemeral: %t, area: %q, capability: %s)\n",
			swiftDot(msg.Name), swiftDirections[msg.Direction], msg.Ephemeral, msg.Area, capability)
	}
	b.WriteString("        case .unknown:\n            return nil\n        }\n    }\n}\n\n")

	b.WriteString("/// A message of the catalog, or `.unknown(type, fields)` for a type this\n/// version does not know (or one that failed to read; see `Frame.decodeError`).\n")
	b.WriteString("public enum Message: Sendable, Equatable {\n")
	for _, msg := range g.m.Messages {
		fmt.Fprintf(&b, "    case %s(%s)\n", swiftMember(msg.Name), g.types[msg.Name.Pascal()])
	}
	b.WriteString("    case unknown(String, KoeValue)\n\n    public var type: MessageType {\n        switch self {\n")
	for _, msg := range g.m.Messages {
		c := swiftDot(msg.Name)
		fmt.Fprintf(&b, "        case .%s: return .%s\n", c, c)
	}
	b.WriteString("        case .unknown(let type, _): return MessageType(rawValue: type)\n        }\n    }\n\n")
	b.WriteString("    /// The message's fields, without `type` and `seq`.\n    public func toValue() -> KoeValue {\n        switch self {\n")
	for _, msg := range g.m.Messages {
		fmt.Fprintf(&b, "        case .%s(let m): return m.toValue()\n", swiftDot(msg.Name))
	}
	b.WriteString("        case .unknown(_, let fields): return fields\n        }\n    }\n\n")
	b.WriteString("    static func read(_ type: MessageType, _ fields: KoeValue, _ context: KoeContext) throws -> Message {\n        switch type {\n")
	for _, msg := range g.m.Messages {
		c := swiftDot(msg.Name)
		fmt.Fprintf(&b, "        case .%s: return .%s(try %s(reader: KoeReader(fields, context)))\n", c, c, g.types[msg.Name.Pascal()])
	}
	b.WriteString("        case .unknown(let raw): return .unknown(raw, fields)\n        }\n    }\n}\n")
	return b.String()
}
