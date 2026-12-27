// SPDX-FileCopyrightText: 2026 Think Big Labs S.L.
// SPDX-License-Identifier: GPL-3.0-or-later

package koegen

import (
	"fmt"
	"strings"
)

// The Kotlin generator writes
// ../protocol/clients/kotlin/koewire/src/generated/kotlin/ai/koecode/koewire. The
// hand-written runtime (src/main/kotlin/ai/koecode/koewire) provides
// KoeValue, the MessagePack codec over msgpack-core, KoeJson, Frame, the
// converters (KC) and the rpc helpers the generated code calls. Both are in
// the package ai.koecode.koewire.

// kotlinRuntimeNames are the top-level identifiers of the hand-written runtime.
var kotlinRuntimeNames = []string{
	"KoeValue", "KoeWireException", "KoeValueConvertible", "KoeReadable", "KoeContext", "KoeReader",
	"KoeConv", "KC", "KoeJson", "KoeMsgPack", "KoeValueSerializer", "KoeBase64Serializer",
	"KoeStringEnumSerializer", "Frame", "Message", "MessageType", "MessageInfo", "Direction",
	"KoeProtocol", "RpcMethod", "RpcMethods", "RpcException",
}

// kotlinShadowed are the names Kotlin and the JVM import by default (and the
// kotlinx.serialization names the generated files import). A generated type
// must not take one: it would hide the standard type in every file of the
// package and in client code. Such a type gets the suffix "Message" (a
// message) or "Type" (a def or an enum): the message `error` is ErrorMessage.
var kotlinShadowed = map[string]bool{
	"Any": true, "Unit": true, "Nothing": true, "String": true, "Int": true, "Long": true, "Short": true,
	"Byte": true, "Char": true, "Boolean": true, "Double": true, "Float": true, "Number": true,
	"Array": true, "ByteArray": true, "List": true, "Map": true, "Set": true, "Collection": true,
	"Iterable": true, "Iterator": true, "Sequence": true, "Pair": true, "Triple": true, "Result": true,
	"Error": true, "Exception": true, "Throwable": true, "Comparable": true, "Enum": true,
	"Annotation": true, "Lazy": true, "Function": true, "Regex": true, "Deprecated": true,
	"Suppress": true, "Override": true, "Object": true, "Class": true, "System": true, "Thread": true,
	"Process": true, "Runtime": true, "Math": true, "Integer": true, "Character": true, "Void": true,
	"Runnable": true, "StringBuilder": true, "CharSequence": true, "Appendable": true,
	"MutableList": true, "MutableMap": true, "MutableSet": true, "HashMap": true, "LinkedHashMap": true,
	"ArrayList": true, "HashSet": true, "LinkedHashSet": true, "RuntimeException": true,
	"IllegalArgumentException": true, "IllegalStateException": true, "Serializable": true,
	"SerialName": true, "Transient": true, "Contextual": true, "KSerializer": true, "Json": true,
}

// kotlinKeywords are Kotlin's hard keywords: escaped with backticks when used
// as a member name.
var kotlinKeywords = map[string]bool{
	"as": true, "break": true, "class": true, "continue": true, "do": true, "else": true, "false": true,
	"for": true, "fun": true, "if": true, "in": true, "interface": true, "is": true, "null": true,
	"object": true, "package": true, "return": true, "super": true, "this": true, "throw": true,
	"true": true, "try": true, "typealias": true, "typeof": true, "val": true, "var": true,
	"when": true, "while": true,
}

// Members every generated class declares besides its fields, and the nested
// names of every generated sealed class.
var (
	kotlinStructMembers  = map[string]bool{"toValue": true, "copy": true, "equals": true, "hashCode": true, "toString": true}
	kotlinMessageMembers = map[string]bool{"messageType": true}
	kotlinNested         = map[string]bool{"Unknown": true, "Companion": true, "Serializer": true}
)

// kotlinMember spells a property: lowerCamel of the canonical words
// (sessionId, rpcResult), keywords escaped.
func kotlinMember(n Name) string {
	if len(n) == 0 {
		return "_"
	}
	s := n[0] + n[1:].Pascal()
	if kotlinKeywords[s] {
		return "`" + s + "`"
	}
	return s
}

// kotlinQuote writes a Kotlin string literal.
func kotlinQuote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '\\', '"', '$':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

type kotlinGen struct{ namer }

// newKotlinGen names every type in Kotlin; collisions are left in err.
func newKotlinGen(m *Model) *kotlinGen {
	g := &kotlinGen{newNamer(m, "Kotlin", "Kotlin type", kotlinRuntimeNames)}
	g.claim(catalogTextName, textsFile)
	g.declareNames()
	return g
}

func generateKotlin(m *Model) (output, error) {
	g := newKotlinGen(m)
	if err := g.failed("Kotlin names"); err != nil {
		return output{}, err
	}
	files := map[string][]byte{
		kotlinDir + "/Messages.kt": []byte(g.messagesFile()),
		kotlinDir + "/Defs.kt":     []byte(g.defsFile()),
		kotlinDir + "/Enums.kt":    []byte(g.enumsFile()),
		kotlinDir + "/Rpc.kt":      []byte(g.rpcFile()),
		kotlinDir + "/Registry.kt": []byte(g.registryFile()),
	}
	src, err := g.textsFile()
	if err != nil {
		return output{}, err
	}
	files[kotlinDir+"/Texts.kt"] = []byte(src)
	return output{files: files, owned: []string{kotlinDir + "/*.kt"}}, nil
}

func (g *kotlinGen) declareNames() {
	cases := map[string]string{}
	g.namer.declareNames(nameRules{
		typeName: func(n Name, suffix string) string {
			s := n.Pascal()
			if kotlinShadowed[s] {
				s += suffix
			}
			return s
		},
		member: func(n Name) string { return strings.Trim(kotlinMember(n), "`") },
		reserved: func(fn string, isMessage bool) bool {
			return kotlinStructMembers[fn] || (isMessage && kotlinMessageMembers[fn]) || isDataComponent(fn)
		},
		message: func(msg *Message) {
			c := msg.Name.Pascal()
			if kotlinNested[c] || c == "MessageInfo" || c == "Direction" || c == "Capability" || cases[c] != "" {
				g.errorf("%s: MessageType.%s is taken", msg.File, c)
			}
			cases[c] = msg.File
		},
		method: func(mt *Method) {
			if kotlinNested[mt.Name.Pascal()] {
				g.errorf("%s: RpcMethods.%s is taken", mt.File, mt.Name.Pascal())
			}
		},
		enum: func(e *Enum, kn string) {
			seen := map[string]bool{}
			for _, v := range e.Values {
				c := enumCaseName(v).Pascal()
				if c == "" || kotlinNested[c] || seen[c] {
					g.errorf("%s: enum value %s: Kotlin object %s is taken in %s", e.File, v, c, kn)
				}
				seen[c] = true
			}
		},
	})
}

// typeName is the Kotlin type of a value of t (without nullability). A
// ByteArray carries its JSON serializer, as a property or element type must.
func (g *kotlinGen) typeName(t *Type) string {
	return spelling{
		prims: map[Kind]string{KString: "String", KInt: "Long", KBool: "Boolean",
			KBytes: "@Serializable(with = KoeBase64Serializer::class) ByteArray", KAny: "KoeValue"},
		array: wrap("List<", ">"),
		dict:  wrap("Map<String, ", ">"),
		other: func(t *Type) string { return g.types[t.Ref] },
	}.of(t)
}

// hasBytes reports whether a field of type t holds a ByteArray (data classes
// compare arrays by reference, so such classes get their own equals).
func hasBytes(t *Type) bool {
	switch t.Kind {
	case KBytes:
		return true
	case KArray, KMap:
		return hasBytes(t.Elem)
	}
	return false
}

// conv is the converter (runtime Convert.kt) that reads a value of type t.
func (g *kotlinGen) conv(t *Type) string {
	return kcConv(func(t *Type) string {
		if t.Kind == KEnum {
			return "KC.enumeration { " + g.typeName(t) + ".of(it) }"
		}
		return "KC.obj { " + g.typeName(t) + ".read(it) }"
	}).of(t)
}

// kotlinEnc turns a value into a KoeValue; the closures over nested lists and
// maps name their parameter by depth (e0, e1…).
var kotlinEnc = valueEnc{
	ctor: map[Kind]string{KString: "KoeValue.Str", KInt: "KoeValue.Int", KBool: "KoeValue.Bool",
		KBytes: "KoeValue.Bin", KArray: "KoeValue.Arr", KMap: "KoeValue.Obj"},
	lambda: func(isMap bool, depth int) (string, string) {
		e := fmt.Sprintf("e%d", depth)
		if isMap {
			return " (_, " + e + ") -> ", e
		}
		return " " + e + " -> ", e
	},
}

func kotlinHeader(b *strings.Builder) {
	generatedHeader(b, spdxSchema)
	b.WriteString("@file:Suppress(\"RedundantVisibilityModifier\", \"unused\")\n\n")
	fmt.Fprintf(b, "package %s\n\n", kotlinPackage)
	b.WriteString("import kotlinx.serialization.SerialName\nimport kotlinx.serialization.Serializable\n\n")
}

// structDecl writes a @Serializable data class (a plain class when it has no
// fields: a data class needs one) with toValue(), a companion that reads it
// (fromValue) and, when it holds a ByteArray, equals/hashCode by content.
// iface is the interface it implements; members is written inside the class.
func (g *kotlinGen) structDecl(b *strings.Builder, kn string, fields []*Field, iface, members string) {
	b.WriteString("@Serializable\n")
	if len(fields) == 0 {
		fmt.Fprintf(b, "public class %s : %s {\n", kn, iface)
	} else {
		fmt.Fprintf(b, "public data class %s(\n", kn)
		for _, f := range fields {
			blockDoc(b, "    ", fieldDoc(f))
			opt := ""
			if !f.Required {
				opt = "? = null"
			}
			fmt.Fprintf(b, "    @SerialName(%s) val %s: %s%s,\n", kotlinQuote(f.Key), kotlinMember(f.Name), g.typeName(f.Type), opt)
		}
		fmt.Fprintf(b, ") : %s {\n", iface)
	}
	b.WriteString(members)

	// toValue
	if len(fields) == 0 {
		b.WriteString("    override fun toValue(): KoeValue = KoeValue.Obj(emptyMap())\n\n")
	} else {
		b.WriteString("    override fun toValue(): KoeValue {\n")
		fmt.Fprintf(b, "        val m = LinkedHashMap<String, KoeValue>(%d)\n", len(fields)*2)
		for _, f := range fields {
			n := kotlinMember(f.Name)
			if f.Required {
				fmt.Fprintf(b, "        m[%s] = %s\n", kotlinQuote(f.Key), kotlinEnc.enc(f.Type, "this."+n, 0))
			} else {
				fmt.Fprintf(b, "        this.%s?.let { v -> m[%s] = %s }\n", n, kotlinQuote(f.Key), kotlinEnc.enc(f.Type, "v", 0))
			}
		}
		b.WriteString("        return KoeValue.Obj(m)\n    }\n\n")
	}

	// equals/hashCode/toString
	bytes := false
	for _, f := range fields {
		bytes = bytes || hasBytes(f.Type)
	}
	switch {
	case len(fields) == 0:
		fmt.Fprintf(b, "    override fun equals(other: Any?): Boolean = other is %s\n\n", kn)
		fmt.Fprintf(b, "    override fun hashCode(): Int = %s.hashCode()\n\n", kotlinQuote(kn))
		fmt.Fprintf(b, "    override fun toString(): String = %s\n\n", kotlinQuote(kn+"()"))
	case bytes:
		var eq, hash []string
		for _, f := range fields {
			n := kotlinMember(f.Name)
			if hasBytes(f.Type) {
				eq = append(eq, fmt.Sprintf("koeDeepEquals(this.%s, other.%s)", n, n))
			} else {
				eq = append(eq, fmt.Sprintf("this.%s == other.%s", n, n))
			}
			hash = append(hash, "this."+n)
		}
		fmt.Fprintf(b, "    override fun equals(other: Any?): Boolean =\n        other is %s &&\n            %s\n\n",
			kn, strings.Join(eq, " &&\n            "))
		fmt.Fprintf(b, "    override fun hashCode(): Int = koeDeepHash(listOf(%s))\n\n", strings.Join(hash, ", "))
	}

	// companion
	fmt.Fprintf(b, "    public companion object : KoeReadable<%s> {\n", kn)
	fmt.Fprintf(b, "        override fun fromValue(value: KoeValue): %s = read(KoeReader(value, KoeContext.root))\n\n", kn)
	if len(fields) == 0 {
		fmt.Fprintf(b, "        internal fun read(r: KoeReader): %s = %s()\n", kn, kn)
	} else {
		fmt.Fprintf(b, "        internal fun read(r: KoeReader): %s = %s(\n", kn, kn)
		for _, f := range fields {
			fn := "opt"
			if f.Required {
				fn = "req"
			}
			fmt.Fprintf(b, "            %s = r.%s(%s, %s),\n", kotlinMember(f.Name), fn, kotlinQuote(f.Key), g.conv(f.Type))
		}
		b.WriteString("        )\n")
	}
	b.WriteString("    }\n}\n\n")
}

var kotlinDirections = map[string]string{"s2c": "ServerToClient", "c2s": "ClientToServer", "both": "Both"}

func (g *kotlinGen) messagesFile() string {
	var b strings.Builder
	kotlinHeader(&b)
	for _, msg := range g.m.Messages {
		kn := g.types[msg.Name.Pascal()]
		blockDoc(&b, "", fmt.Sprintf("The message `%s` (%s).\n\n%s", msg.Type, flags(msg), msg.Description))
		members := fmt.Sprintf("    override val messageType: MessageType get() = MessageType.%s\n\n", msg.Name.Pascal())
		g.structDecl(&b, kn, msg.Fields, "Message", members)
	}
	return trimFile(&b)
}

func (g *kotlinGen) defsFile() string {
	var b strings.Builder
	kotlinHeader(&b)
	for _, d := range g.m.Defs {
		blockDoc(&b, "", fmt.Sprintf("The def %s.\n\n%s", d.Name.Pascal(), d.Description))
		g.structDecl(&b, g.types[d.Name.Pascal()], d.Fields, "KoeValueConvertible", "")
	}
	return trimFile(&b)
}

// sealedEnum writes a sealed class of string values: one data object per
// value and `Unknown(<unknownField>)` for the rest, with of(), knownCases and a
// kotlinx serializer. Inside it the standard types are spelt in full, as a
// value may take a standard name (`List`).
func sealedEnum(b *strings.Builder, pkg, kn, unknownField string, values, objects []string, extra string) {
	fmt.Fprintf(b, "@Serializable(with = %s.Serializer::class)\n", kn)
	fmt.Fprintf(b, "public sealed class %s(public val rawValue: kotlin.String) {\n", kn)
	for i, v := range values {
		fmt.Fprintf(b, "    public data object %s : %s(%s)\n\n", objects[i], kn, kotlinQuote(v))
	}
	b.WriteString("    /** A value this version does not know. */\n")
	fmt.Fprintf(b, "    public data class Unknown(val %s: kotlin.String) : %s(%s)\n\n", unknownField, kn, unknownField)
	b.WriteString("    /** Whether the value is one the schema lists. */\n")
	b.WriteString("    public val isKnown: kotlin.Boolean get() = this !is Unknown\n\n")
	b.WriteString("    override fun toString(): kotlin.String = rawValue\n\n")
	b.WriteString(extra)
	b.WriteString("    public companion object {\n")
	b.WriteString("        /** The values the schema lists. */\n")
	fmt.Fprintf(b, "        public val knownCases: kotlin.collections.List<%s> by lazy {\n            listOf(\n", kn)
	for _, o := range objects {
		fmt.Fprintf(b, "                %s,\n", o)
	}
	b.WriteString("            )\n        }\n\n")
	fmt.Fprintf(b, "        /** The value of a raw string; one the schema does not list is [Unknown]. */\n")
	fmt.Fprintf(b, "        public fun of(raw: kotlin.String): %s = when (raw) {\n", kn)
	for i, v := range values {
		fmt.Fprintf(b, "            %s -> %s\n", kotlinQuote(v), objects[i])
	}
	b.WriteString("            else -> Unknown(raw)\n        }\n    }\n\n")
	fmt.Fprintf(b, "    internal object Serializer : KoeStringEnumSerializer<%s>(%s, { of(it) }, { it.rawValue })\n}\n\n",
		kn, kotlinQuote(pkg+"."+kn))
}

func (g *kotlinGen) enumsFile() string {
	var b strings.Builder
	kotlinHeader(&b)
	for _, e := range g.m.Enums {
		kn := g.types[e.Name.Pascal()]
		what := "The def " + e.Name.Pascal()
		if e.Inline {
			what = "An inline enum of " + e.File
		}
		blockDoc(&b, "", fmt.Sprintf("%s. A value this version does not know is kept as `Unknown`.\n\n%s", what, e.Description))
		var objects []string
		for _, v := range e.Values {
			objects = append(objects, enumCaseName(v).Pascal())
		}
		sealedEnum(&b, kotlinPackage, kn, "raw", e.Values, objects, "")
	}
	return trimFile(&b)
}

func (g *kotlinGen) rpcFile() string {
	var b strings.Builder
	kotlinHeader(&b)
	b.WriteString("/**\n * The rpc methods of the schema (rpc/<method>.json). Call one with\n")
	b.WriteString(" * `Rpc.call(id, RpcMethods.EngineInfo, params)` and read its answer with\n")
	b.WriteString(" * `rpcResult.result(RpcMethods.EngineInfo)`.\n */\n")
	b.WriteString("public object RpcMethods {\n    /** The wire names of every method. */\n")
	b.WriteString("    public val all: kotlin.collections.List<kotlin.String> = listOf(\n")
	for _, mt := range g.m.Methods {
		fmt.Fprintf(&b, "        %s,\n", kotlinQuote(mt.Method))
	}
	b.WriteString("    )\n")
	for _, mt := range g.m.Methods {
		p := g.types[mt.Params.Name.Pascal()]
		r := g.types[mt.Result.Name.Pascal()]
		b.WriteString("\n")
		blockDoc(&b, "    ", fmt.Sprintf("`%s`: %s", mt.Method, mt.Description))
		fmt.Fprintf(&b, "    public object %s : RpcMethod<%s, %s> {\n", mt.Name.Pascal(), p, r)
		fmt.Fprintf(&b, "        override val name: kotlin.String = %s\n\n", kotlinQuote(mt.Method))
		fmt.Fprintf(&b, "        override fun params(value: KoeValue): %s = %s.fromValue(value)\n\n", p, p)
		fmt.Fprintf(&b, "        override fun result(value: KoeValue): %s = %s.fromValue(value)\n    }\n", r, r)
	}
	b.WriteString("}\n\n")
	for _, mt := range g.m.Methods {
		blockDoc(&b, "", fmt.Sprintf("The params of the rpc method `%s`.\n\n%s", mt.Method, mt.Params.Description))
		g.structDecl(&b, g.types[mt.Params.Name.Pascal()], mt.Params.Fields, "KoeValueConvertible", "")
		blockDoc(&b, "", fmt.Sprintf("The result of the rpc method `%s`.\n\n%s", mt.Method, mt.Result.Description))
		g.structDecl(&b, g.types[mt.Result.Name.Pascal()], mt.Result.Fields, "KoeValueConvertible", "")
	}
	return trimFile(&b)
}

func (g *kotlinGen) registryFile() string {
	var b strings.Builder
	generatedHeader(&b, spdxSchema)
	fmt.Fprintf(&b, "package %s\n\nimport kotlinx.serialization.Serializable\n\n", kotlinPackage)
	fmt.Fprintf(&b, "/** Protocol line of the schema (koecode.asyncapi.yaml info.x-protocol-version). */\n")
	fmt.Fprintf(&b, "internal const val KOE_PROTOCOL_VERSION: Int = %d\n\n", g.m.ProtocolVersion)
	fmt.Fprintf(&b, "/** Oldest protocol line this schema still speaks. */\n")
	fmt.Fprintf(&b, "internal const val KOE_MIN_PROTOCOL_VERSION: Int = %d\n\n", g.m.MinProtocolVersion)

	// MessageType
	var values, objects []string
	for _, msg := range g.m.Messages {
		values = append(values, msg.Type)
		objects = append(objects, msg.Name.Pascal())
	}
	var info strings.Builder
	info.WriteString("    /** The catalog entry of the type; null when unknown. */\n")
	info.WriteString("    public val info: MessageInfo?\n        get() = when (this) {\n")
	capType := g.types["Capability"]
	for _, msg := range g.m.Messages {
		capability := "null"
		if msg.Capability != "" {
			capability = capType + "." + splitWords(msg.Capability).Pascal()
		}
		fmt.Fprintf(&info, "            %s -> MessageInfo(Direction.%s, %t, %s, %s)\n",
			msg.Name.Pascal(), kotlinDirections[msg.Direction], msg.Ephemeral, kotlinQuote(msg.Area), capability)
	}
	info.WriteString("            is Unknown -> null\n        }\n\n")
	b.WriteString("/** The value of a frame's `type`. A type this version does not know is [Unknown]. */\n")
	sealedEnum(&b, kotlinPackage, "MessageType", "rawType", values, objects, info.String())

	// Message
	b.WriteString("/**\n * A message of the catalog: every generated message class implements it, and\n")
	b.WriteString(" * [Unknown] holds a type this version does not know (or one that failed to\n")
	b.WriteString(" * read; see [Frame.decodeError]).\n */\n")
	b.WriteString("public sealed interface Message : KoeValueConvertible {\n")
	b.WriteString("    public val messageType: MessageType\n\n")
	b.WriteString("    /** A message of a type this version does not know: its type and fields (without `type` and `seq`). */\n")
	b.WriteString("    public data class Unknown(val rawType: String, val raw: KoeValue) : Message {\n")
	b.WriteString("        override val messageType: MessageType get() = MessageType.of(rawType)\n\n")
	b.WriteString("        override fun toValue(): KoeValue = raw\n    }\n}\n\n")

	b.WriteString("/** Reads the fields of a frame (without `type` and `seq`) as the message of its type. */\n")
	b.WriteString("internal fun readMessage(type: MessageType, fields: KoeValue, context: KoeContext): Message = when (type) {\n")
	for _, msg := range g.m.Messages {
		fmt.Fprintf(&b, "    MessageType.%s -> %s.read(KoeReader(fields, context))\n", msg.Name.Pascal(), g.types[msg.Name.Pascal()])
	}
	b.WriteString("    is MessageType.Unknown -> Message.Unknown(type.rawType, fields)\n}\n")
	return b.String()
}

// isDataComponent reports a name a Kotlin data class declares itself:
// component1(), component2()… for destructuring. Other names that start
// with "component" (components, componentId) are free.
func isDataComponent(fn string) bool {
	digits, ok := strings.CutPrefix(fn, "component")
	if !ok || digits == "" {
		return false
	}
	for _, r := range digits {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
