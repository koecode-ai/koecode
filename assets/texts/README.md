# KoeCode's interface texts

This folder is meant to be the only place where the interface texts of KoeCode are written, in English and
Spanish, for every app: the Apple app (Mac, iPhone and iPad, Apple Watch and widgets), the Android app and
the desktop app (Windows and Linux). Each app's build generates its tables from it, so no platform can say
something else or keep an old text, and a new language is one file per area.

`source/` is the source: texts are written and changed there, by hand. The Apple apps build their tables from it
and read them through the generated `L10n` ([The Swift accessors](#the-swift-accessors)); the desktop app builds its
table from it and reads it through `t` of `@koe/texts`, typed by the generated `keys.ts` ([The TypeScript
keys](#the-typescript-keys)); the Android app builds its tables from it in Gradle and reads them as `R.string` and
`R.plurals` ([Targets](#targets)); the engine's texts reach the three apps from it ([The engine's texts](#the-engines-texts)).
No app keeps a copy ([No copies](#no-copies)), and every key is used by the code of an app ([Unused keys](#unused-keys)).

```text
assets/texts/
├── README.md        # this file
├── go.mod           # module koecode.ai/texts (go 1.22, standard library only)
├── *.go             # package texts: read and check the catalog, generate each target
├── cmd/texts/       # the command: generate, engine, spoken, check, swift, typescript, cli
├── testdata/        # fixtures of the tests (a small catalog and its golden outputs)
└── source/          # THE CATALOG, and nothing else
    ├── <area>.en.arb  # the template: the English texts and their metadata
    ├── <area>.es.arb  # the Spanish texts, and nothing else
    ├── engine.es.arb  # the Spanish of the engine's texts (see "The engine's texts"); no English file
    ├── spoken.<lang>.arb # what the voice says and understands, one file per voice language (see "The voice")
    └── glossary.json  # forbidden and preferred terms, per language
```

## The catalog

### Format: ARB

Each file is [ARB](https://github.com/google/app-resource-bundle/wiki/ApplicationResourceBundleSpecification):
a JSON object with a key, its message in ICU MessageFormat and, in the template, an `@key` entry with its
metadata.

```json
{
  "@@locale": "en",
  "knowledge_delete_title": "Delete “{name}”?",
  "@knowledge_delete_title": {
    "description": "Title of the confirmation before deleting a knowledge entry.",
    "placeholders": {
      "name": {"type": "string"}
    }
  },
  "lines_more": "{count, plural, one {… {count} more line} other {… {count} more lines}}",
  "@lines_more": {
    "placeholders": {
      "count": {"type": "int"}
    }
  }
}
```

- `@@locale` comes first and is the language of the file name.
- Keys are `snake_case` (lowercase letters, digits and single underscores, starting with a letter) and are
  named by function, not by platform.
- A key is written once in the whole catalog, in one area.
- Each file is sorted by key, and an `@key` comes right after its key. Conflicts between sessions stay small
  and their resolution is obvious.
- The English file (`<area>.en.arb`) has the texts and their metadata. The Spanish file, like any
  translation, has only `@@locale` and the texts, with exactly the keys of the English file of its area.

The metadata of `@key`, all optional, and nothing else:

| Field | Type | Meaning |
|---|---|---|
| `description` | string | for whoever translates: where the text goes and what it means |
| `placeholders` | object | the arguments, `name → {"type": "string" \| "int", "description"?, "example"?}`, in the order the apps pass them |
| `x-platforms` | list of ids | the platforms the key reaches; without it, every platform |
| `x-platforms-reason` | string | why no text common to every platform fits; required with `x-platforms` |
| `x-apple-key` | string | the key's name in Apple's tables when it is not the catalog's (see below) |
| `x-same-text-reason` | string | why the key is a piece apart from the other keys with its English text ([Same text, two keys](#same-text-two-keys)) |
| `x-loc-key` | string | who sends the key's name as the `loc-key` of an APNs alert, which iOS looks up in the app's table: the key is used by the Apple apps with no code naming it ([Unused keys](#unused-keys)) |

### Areas

Every area has a file in every language: `common`, `sessions`, `chat`, `plans`, `pairing`, `engines`,
`settings`, `voice`, `files`, `git`, `knowledge`, `tasks`, `processes`, `account`, `notifications`,
`onboarding`, `watch` and `system`. Two more have rules of their own: `engine`, the translations of the engine's
texts ([The engine's texts](#the-engines-texts)), and `spoken`, the voice's phrases in the voice's languages
([The voice](#the-voice-spoken)). An area only says where a key is written; it changes nothing in the
output. `system` holds the Info.plist texts of the Apple apps (the permission prompts): each one has
`x-apple-key` (its Info.plist key, such as `NSMicrophoneUsageDescription`) and `x-platforms` of `mac` or
`ios`, and the Apple target writes them to `InfoPlist.strings`.

`x-apple-key` is also how a key keeps an Apple name that is not `snake_case` (`plan_status_needsAttention`)
until the Apple app's code uses the catalog's name.

### Placeholders

An argument is written `{name}` and declared in `placeholders` with its type, `string` or `int` (`double`
will be added when a text needs one). Dates, durations and amounts are formatted by the app and arrive as
a `string`. Every argument of the English text is declared and every declared argument is used. Each
translation uses exactly the arguments of the English text, in any order.

A placeholder's name says what the argument is (`{project}`, `{count}`, `{when}`), never its position:
it is the argument's label in the apps' accessors (`L10n.projectRootKeptByEngine(project:)` on Apple). Names
are lowerCamelCase: letters and digits, starting with a lowercase letter.

The generator writes the arguments of each platform by the order of their declaration, which is the order
the apps pass them: `%1$@` and `%1$lld` on Apple, `%1$s` and `%1$d` on Android, `{0}`, `{1}`… on the
desktop.

### Plurals

A subset of ICU: `{count, plural, one {…} other {…}}`, only over an `int` argument, with the forms `one`
and `other` required and `zero`, `two`, `few` and `many` optional (Spanish has `many` for large round
numbers; every platform falls back to `other`). Inside a form, `#` is the number. A text has at most one
plural, and text around it is allowed. There is no `select` nor `selectordinal`, no plural inside another
and no explicit `=N` form: a text that depends on gender or on a case is written so that it does not, or
becomes one key per case.

A key whose text has a plural in one language is a plural in all of them, on every target: a language
whose text has none (English "Wait {count} min" against a Spanish plural, or the reverse) reads the same
for every count, its text being the form `other`. So a key never is a string in one language and a
plural in another.

Quoting is ICU's: `''` is an apostrophe, an apostrophe before a brace (or before `#` in a form) starts a
quoted literal (`'{'`), and any other apostrophe («don't») is literal.

### Keys of one platform: `x-platforms`

A key has one text, for every platform. When a platform really needs to say something else (tap or
click, AirPods or headphones), there are two keys, each with its `x-platforms` and an `x-platforms-reason`
that says why no common text fits. `x-platforms` is not for saying that a platform does not use a key yet:
when another platform builds that screen, it uses the same key. The platform ids are the guide's, read from
`assets/guide/source/index.json` (`mac`, `ios`, `watch`, `android`, `desktop`): there is no second list. Each app
an `x-platforms` names must use the key, or `x-platforms` lies and `check` fails ([Unused keys](#unused-keys)).

### The glossary: `source/glossary.json`

Per language, `terms` lists forbidden terms with the preferred one (`{"forbidden": "fichero",
"preferred": "archivo"}`), matched as whole words without regard to case, `exceptions` lists the texts that
keep a forbidden term on purpose, and `notes` lists the rules that depend on context (`{"terms": […],
"note": "…"}`). It is read strictly: an unknown field is an error.

The glossary reads everything a person reads or hears of the catalog: every `<area>.<lang>.arb`, the engine's
translations, `engine.<lang>.arb`, and the voice's phrases, `spoken.<lang>.arb` (its words are not texts, and
it does not read them).

An exception lets one key keep one term, with the reason written next to it:

```json
"exceptions": [
  {"key": "mcp_error_io", "term": "configuración", "reason": "Names Claude Code's configuration file, not the settings."}
]
```

The key is an interface key or an engine code. An exception is read strictly too: it needs its key, its term
(one of the language's forbidden terms) and its reason, and it is an error when the key is not in the catalog
or when the key's text no longer has the term, so an exception cannot outlive the text it was written for.
There is no other way around a term: no patterns, and no exception that covers more than one key.

The Spanish glossary is the user's:

| Rule | How |
|---|---|
| «Eliminar», not «Borrar» | terms (`borrar`, `borra`, `borrado`…) |
| «archivo», not «fichero» | terms |
| «Rechazar» in permissions | terms (`denegar`, `deniega`…) |
| «Ajustes» as the name of the settings | term `configuración` |
| «equipo» for the engine's machine | terms `ordenador`, `máquina` |
| «la terminal» | terms `el terminal`, `del terminal`… |
| «Iniciar» for sessions and agents, «Lanzar» for plans | note: depends on what starts, not checked |
| «Vuelve a intentarlo» in sentences, «Reintentar» on buttons | note: depends on where the text goes, not checked |

The glossary is a rule of the catalog like any other: every appearance of a forbidden term that no exception
covers is a problem, which names the file, the key, the term as written and the preferred one
(`source/settings.es.arb: settings: «Configuración» → «Ajustes»: …`). `check` fails on it, and
`generate`, `engine`, `swift`, `typescript` and `cli` refuse the catalog, so no app builds with a forbidden term.
The way out is to write the preferred term, or, when the term is right there, an exception with its reason.

### Same text, two keys

`check` also reports the interface keys whose English is the same text, which may be one piece of interface
with two names. Each group lists its keys; one piece has one key, so the usual way out of a group is to
join its keys into the oldest one and rename the code that used the others.

Two texts are the same when they are equal after this normalization, and only this:

- without regard to case;
- every run of characters that are neither letters nor digits counts as one space, and the text is trimmed:
  spaces, punctuation and typography do not count («…» and `...`, straight and curly quotes and
  apostrophes, a final colon or full stop);
- each argument is `{}`, without its name (`{done} of {total}` is `{count} of {limit}`), and so is `#`;
- a plural is compared form by form, in CLDR order.

A format with no letter outside its arguments (`{position}/{total}`, `+{count}`) is left out: there is
nothing in it to be one piece or another. Engine codes are not in the report: their English is the
engine's.

When the keys of a group are really different pieces, each of them says why in `x-same-text-reason`: a
generic word in different places (naming them), a Spanish that differs by gender or function («Ninguno»,
«Ninguna»), or a key that cannot reach the platforms of the other. The report lists each group whose keys
all have their reason, with the reasons, and then, apart, each group without them (`same text without a
reason:`), naming the keys that lack one when some have it, and the summary line counts both. A group without
a reason does not change the exit status, but it is a piece of interface with two names waiting to be joined
or given its reasons. A reason is read strictly: `x-same-text-reason` on a key that is in no group, because the
other key was joined or its text changed, is an error.

### Adding a language

A language is one file per area: copy each `<area>.en.arb` to `<area>.<lang>.arb` (a two- or three-letter
code), set `@@locale`, translate every text keeping its placeholders and plural forms, and remove every
`@key` entry. `check` tells what is missing. Each app then has to offer the language (Apple's known
regions, Android's `resConfigs`, the desktop's list of languages). There is no translation tool: whoever
wants a language brings its files.

## The engine's texts

The engine sends the texts a person reads as a `Text`: a code, its arguments and an English fallback. The
engine's catalog, [`protocol/schema/koewire/texts.yaml`](../../protocol/schema/koewire/texts.yaml), is the single source
of the codes, their arguments and their English. This catalog never copies it: there is no `engine.en.arb`,
and the generator reads `texts.yaml` every time it runs (or another file, with `-schema`). What lives here
is only the translation of each code, one file per language other than English, `source/engine.<lang>.arb`:

```json
{
  "@@locale": "es",
  "alert_plan_step_stopped": "El paso #{number} «{title}» está parado. {why}",
  "plan_stop_checkpoint": "Está terminado y es un punto de control: espera a que se acepte para que el plan siga."
}
```

The key is the code itself, and the text is the engine's kind of template: literal text and `{name}` for an
argument, in any order, with no plural (the engine has none) and no literal brace. The file follows the
rules of every ARB file (sorted, `@@locale` first, no metadata: the arguments are the code's). The
glossary reads it like any other file of the catalog.

**A new code.** Whoever adds a code to `texts.yaml` writes its Spanish in `engine.es.arb` in the same
commit. Until then `check` fails, and so do the engine's quick check (`engine/scripts/ci.sh --quick`
runs this folder's tests and `check` when `protocol/schema/koewire/texts.yaml` changes), the quick checks of the apps
(when this folder or `texts.yaml` changes) and the build of each app that generates its engine table, which
names the file and the code: `source/engine.es.arb: <code>: missing: every code of protocol/schema/koewire/texts.yaml has
its text in every language`. A code removed from `texts.yaml` must leave `engine.es.arb` too.

**The tables.** `texts engine -target <target> -out <dir>` writes the engine table of an app, one per
language, with every code of `texts.yaml` keyed `engine_text_<code>`: the English from `texts.yaml`, the
other languages from `engine.<lang>.arb`. No interface key starts with `engine_text_`, so the two kinds of
key never meet in a table.

| Target | What it writes |
|---|---|
| `apple` | `<lang>.lproj/EngineTexts.strings`, with `{name}` for an argument |
| `android` | `values/engine_texts.xml` and `values-<lang>/engine_texts.xml`, with `%<n>$s` for the n-th argument of the code in `texts.yaml` (the app formats every argument into a string first), escaped as the `android` target escapes |
| `desktop` | `<lang>.json`, an object sorted by key, with `{name}` for an argument |

Each app's renderer fills the template of its language and falls back to the `Text`'s own `text` when it
cannot.

**The hooks.** Each app's build runs `texts engine` for its target, and no app keeps a copy of the table:

- **Apple**: the Xcode phase «Generate the Engine's Texts» (`apple/scripts/build-engine-texts.sh`) of the
  macOS app, the iOS app and NotificationServiceExtension writes `en.lproj/EngineTexts.strings` and
  `es.lproj/EngineTexts.strings` into each bundle's resources; on a failure Xcode shows every line of the
  generator after `error: assets/texts:`.
- **Android**: the Gradle task `generate<Variant>EngineTexts` (`android/app/build.gradle.kts`) of every variant
  adds `values/engine_texts.xml` and `values-es/engine_texts.xml` to the variant's resources, under the build
  folder, so `R.string.engine_text_<code>` is an ordinary resource; on a failure the build fails with every line
  of the generator after `assets/texts:`.
- **Desktop**: the Vite plugin `engineTexts()` (`desktop/packages/shell/vite/engineTexts.ts`) generates `en.json`
  and `es.json` into a folder under the git-ignored `desktop/node_modules/.cache/` that it removes once read, and
  hands them to the window as the module `virtual:koe-engine-texts`, which `@koe/shell`'s renderer reads. The app's
  build, `vite` dev (which generates the table again when `source/` or `texts.yaml` changes) and the Vitest of every
  package that reaches `@koe/shell` load it; on a failure the build fails with every line of the generator after
  `assets/texts:`.

The engine rule, in `check`; each case has its test in `engine_test.go`:

| Rule | Test |
|---|---|
| Every code of `texts.yaml` has its text in every language of the catalog | `TestEngineRuleCodeWithoutSpanish` |
| Every language other than English has its `engine.<lang>.arb` | `TestEngineRuleLanguageWithoutFile` |
| No text for a code that is not in `texts.yaml` | `TestEngineRuleSpanishWithoutCode` |
| A text uses every argument of its code… | `TestEngineRuleArgumentMissing` |
| …and no other | `TestEngineRuleArgumentUndeclared` |
| There is no `engine.en.arb`: the English is `texts.yaml`'s | `TestEngineRuleNoEnglishFile` |
| A text has only literal text and `{name}`: no plural, no literal brace | `TestEngineRuleOnlyArguments` |
| The file follows the rules of an ARB file (sorted, for example) | `TestEngineRuleFileRules` |
| No interface key starts with `engine_text_` | `TestEngineRuleNoInterfaceKeyWithThePrefix` |
| `texts.yaml` is read in the form koegen writes it, and any other form fails naming the line | `TestEngineYAMLForms` |
| The English of every target follows `texts.yaml` | `TestEngineEnglishIsTheSchemas` |

## The voice: `spoken`

The voice says some phrases aloud (a permission request, «Speak now», the test phrase of a voice…) and
understands some words in an answer («yes», «cancel», «always», the number of an option). They follow the
voice's language, not the interface's, so the area `spoken` has its own list of languages, many more than
the interface's English and Spanish. Each language is one file, `source/spoken.<lang>.arb`, and English is
the template, with the metadata. The voice's languages are not the apps' languages: no app offers its
interface, or its store listing, in a language because the voice speaks it.

```json
{
  "@@locale": "en",
  "@@x-languages": ["bg", "hr", "cs", "…", "en", "…", "es", "…"],
  "@@x-words": {
    "affirmative": ["allow", "yes", "…"],
    "negative": ["cancel", "no", "…"],
    "always": ["always", "every time", "…"],
    "numbers": {"1": ["one"], "2": ["two"], "3": ["three"], "4": ["four"], "5": ["five"]}
  },
  "spoken_permission_read_detail": "I need permission to read {detail}.",
  "@spoken_permission_read_detail": {
    "description": "What the voice says when the agent asks to read a file, naming it.",
    "placeholders": {"detail": {"type": "string", "description": "The file."}}
  },
  "spoken_test_phrase": "Hello, this is a voice test in English.",
  "@spoken_test_phrase": {
    "description": "What a voice reads when it is tried in the settings, in its own language.",
    "x-fallback": "1, 2, 3, 4, 5, 6, 7, 8, 9, 10."
  }
}
```

- **The languages.** `@@x-languages`, only in `spoken.en.arb`, lists the voice's languages in order. Every
  language of the list has its file, and there is no file of a language outside it. The order is the order
  in which the apps try the words of the other languages when an answer is not in the voice's own: the same
  in every app.
- **The phrases.** Keys start with `spoken_`, and no other key does. A phrase has only literal text and
  `{name}` arguments, which the apps fill by name: no plurals. Otherwise the rules of every area hold: keys in
  `snake_case`, written once in the whole catalog, sorted files, the same arguments in every language, the
  glossary (on `spoken.es.arb`, since a person hears it) and the same-text report, which compares the
  phrases with the interface's keys.
- **The words.** `@@x-words` in each file holds that language's words: the `affirmative`, `negative` and
  `always` lists, and `numbers`, the words of 1 to 5 (the options of a question read aloud). They are data,
  not texts: written in lowercase, as the apps compare them with what was heard; a phrase of several words is
  matched as a whole. A word names the same number in every language, since the apps read a number in any of
  them. A language may have no words; English and Spanish have them.

**A missing phrase.** There is one rule, and the generator applies it, so no app repeats it in its code:

1. English and Spanish, the interface's languages, have every phrase: a missing one breaks `check`, and the
   build of every app.
2. Another voice language may lack a phrase. It then says the phrase's `x-fallback` if it has one, and the
   English otherwise. `x-fallback` is for a phrase whose English would be wrong in another voice: the test
   phrase says it is «in English», so a voice without its own reads numbers instead.
3. A code that is not a voice language says the same: each phrase's `x-fallback`, or its English.

**The table.** `texts spoken -target <target> -out <dir>` writes `spoken.json`, the same for every app
(but for the phrases that `x-platforms` leaves out), with every phrase already resolved by that rule:

```json
{
  "languages": ["bg", "…"],
  "fallback": {"spoken_permission_read_detail": "I need permission to read {detail}.", "…": "…"},
  "texts": {"bg": {"spoken_permission_read_detail": "…", "…": "…"}, "…": {}},
  "fallbackWords": {"affirmative": ["allow", "…"], "negative": ["cancel", "…"], "always": ["always", "…"]},
  "words": {"bg": {"affirmative": ["…"], "negative": ["…"], "always": ["…"]}, "…": {}},
  "numbers": {"cinco": 5, "…": 0}
}
```

An app looks a phrase up in `texts[<language>]`, or in `fallback` when the language is not there, and fills
its arguments. It tries the words of the voice's language first, `words[<language>]`, or `fallbackWords`
when the language has none or is not a language of the voice (the English words: the same rule as a
phrase's); then those of the other languages that have words, in the order of `languages`. It reads a
number in `numbers`. How it matches a word (whole words, a phrase as a
whole, «always» before «no» before «yes») is its code.

### Adding a language of the voice

Copy `spoken.en.arb` to `spoken.<lang>.arb`, set `@@locale`, remove `@@x-languages` and every `@key`
entry, and translate the phrases you can, keeping their `{…}` arguments: a phrase left out follows the rule
above. Write the language's `@@x-words` (lowercase; leave it out if the voice cannot hear the language), and
add the code to `@@x-languages` in `spoken.en.arb`. `check` tells what is wrong. Each app speaks it once its
speech engines can: the table already holds it. As for the interface, there is no translation tool:
whoever wants a language brings its file.

## Rules

`check` enforces each of these; each has a test that breaks it (`rules_test.go`, `generate_test.go`,
`same_text_test.go`, `spoken_test.go`, `usage_test.go`, `cmd/texts/main_test.go`).

| Rule | Test |
|---|---|
| `source/` holds only `<area>.<lang>.arb` files and `glossary.json`, no folders | `TestRuleUnexpectedFile` |
| The area is one of the list | `TestRuleUnknownArea` |
| Every area has a file in every language, and there is an English file | `TestRuleEveryLanguage` |
| Each file is a JSON object | `TestRuleInvalidJSON` |
| `@@locale` comes first and is the language of the file name | `TestRuleLocale` |
| No unknown field: in the file, in `@key` or in a placeholder | `TestRuleUnknownField` |
| Keys are `snake_case` | `TestRuleSnakeCase` |
| A text is a non-empty string | `TestRuleTextIsAString` |
| Each file is sorted by key | `TestRuleSorted` |
| An `@key` comes right after its key; no `@key` without its text | `TestRuleMetadataFollowsItsText` |
| A translation holds only texts | `TestRuleTranslationHoldsOnlyTexts` |
| A key is written once: in the file and in the catalog | `TestRuleKeyOnceInTheCatalog` |
| A translation has exactly the keys of the English file of its area | `TestRuleSameKeysInEveryLanguage` |
| Every argument of the English text is declared | `TestRulePlaceholderUndeclared` |
| Every declared argument is used | `TestRulePlaceholderUnused` |
| A translation uses every argument… | `TestRulePlaceholderMissingInTranslation` |
| …and no other (in any order: `TestRuleTranslationsInAnyOrder`) | `TestRulePlaceholderExtraInTranslation` |
| The type of an argument is `string` or `int` | `TestRulePlaceholderType` |
| A placeholder's name is lowerCamelCase | `TestRulePlaceholderName` |
| No placeholder of the real catalog is named by its position (`arg1`…) | `TestRealCatalog` |
| A plural has `one` and `other` | `TestRulePluralNeedsOneAndOther` |
| A plural's forms are CLDR categories, once each, without `=N` | `TestRulePluralForms` |
| A plural is over an `int` | `TestRulePluralOverInt` |
| No `select`, `selectordinal` nor other argument type | `TestRuleNoSelect` |
| No plural inside a plural | `TestRuleNoNestedPlural` |
| At most one plural per text | `TestRuleOnePluralPerText` |
| The ICU message is well formed: braces and quotes closed | `TestRuleUnclosedBraces` |
| `x-platforms` is a non-empty list of the guide's platforms, without repeats, with `x-platforms-reason` | `TestRulePlatforms` |
| A key of `system` has `x-apple-key` and `x-platforms` of `mac` or `ios` | `TestRuleSystemArea` |
| On Apple, two keys do not get the same name in a table (`check -target apple`) | `TestRuleAppleNameOnce` |
| `glossary.json` exists, is read strictly and names languages of the catalog | `TestGlossaryStrict` |
| A forbidden term is an error naming the file, the key, the term and the preferred one, and `generate` refuses it | `TestGlossaryFinding` |
| The glossary reads the engine's translations too | `TestGlossaryReadsTheEngine` |
| `check`, `generate` and `engine` fail on a forbidden term in an area and in `engine.<lang>.arb`, naming both | `TestCheckFails` (`cmd/texts`) |
| An exception keeps one term in one key… | `TestGlossaryExceptionAdmitted` |
| …and is read strictly: key, term and reason, the term one of the glossary's | `TestGlossaryExceptionStrict` |
| An exception whose text no longer has the term is an error | `TestGlossaryExceptionStale` |
| An exception on a key that is not in the catalog is an error | `TestGlossaryExceptionUnknownKey` |
| The same-text report normalizes case, spaces, punctuation, typography, argument names and plurals, and leaves out formats with no letters | `TestSameTextNormalization` |
| The report lists a group without a reason apart… | `TestSameTextGroupWithoutReason` |
| …and a group with every reason, with them | `TestSameTextGroupWithReason` |
| `x-same-text-reason` on a key in no group is an error | `TestRuleSameTextReasonStale` |
| The voice: its marker, plural, order, `snake_case`, prefix, words, numbers and fields, each broken in `spoken.<lang>.arb` | `TestSpokenRules` |
| The voice: a file of a language outside `@@x-languages`, and a language of the list without its file | `TestSpokenUnknownLanguage` |
| The voice: a key of `spoken` that is also in another area | `TestSpokenKeyOnceInTheCatalog` |
| The voice: the glossary reads `spoken.es.arb` | `TestSpokenGlossary` |
| The voice: the same-text report compares the phrases with the interface's keys | `TestSpokenSameText` |
| The voice: a missing phrase follows the one rule, and every app gets the same table | `TestSpokenMissingPhrase`, `TestRealSpoken` |
| A common key no app uses is unused, with and without a target | `TestUsesCommonKeyWithoutUse`, `TestCheckFailsOnAnUnusedKey` (`cmd/texts`) |
| A key with `x-platforms` is unused when an app it names does not use it; a target judges its own app | `TestUsesPlatformKeyNotUsedByItsApp`, `TestCheckFailsOnAnUnusedKey` |
| Removing the only use of a key, a phrase of the voice's too, leaves it unused | `TestUsesRemovingTheOnlyUse` |
| How each app names a key, and no pattern nor prefix | `TestUsesHowEachAppNamesAKey` |
| A use in a test, in generated code, in a script or in other people's code is not a use | `TestUsesNotTestsNorGenerated` |
| The keys of `system` and a key with `x-loc-key` are the Apple apps'; `x-loc-key` only on a key of iOS | `TestUsesSystemAndLocKey` |
| The repository's catalog has no unused key | `TestRealUses` |

## Targets

| Target | Platforms | What it writes |
|---|---|---|
| `apple` | `mac`, `ios`, `watch` | `<platform>/<lang>.lproj/Localizable.strings` (texts without a plural), `Localizable.stringsdict` (plurals) and, on `mac` and `ios`, `InfoPlist.strings` (the `system` area). Arguments `%1$@` and `%1$lld`; a literal `%` is `%%` in a text with arguments and stays `%` in one without, which Apple shows unformatted |
| `android` | `android` | `values/strings.xml` (English) and `values-<lang>/strings.xml`, with `<string>` and `<plurals>`. Arguments `%1$s` and `%1$d`. Escapes: `\'`, `\"`, `\\`, `\n`, `\t`, a leading `\@` or `\?`, `&lt;`, `&amp;`, `%%` in a text with arguments (one without that holds a `%` gets `formatted="false"`), and `\u0020` for spaces that aapt2 would trim or collapse |
| `desktop` | `desktop` | `<lang>.json`: an object sorted by key; a plural is an object of its forms (`{"one": …, "other": …}`) for `Intl.PluralRules`. Arguments `{0}`, `{1}`… |

A key reaches a target when its platforms (all, without `x-platforms`) include one of the target's. A
plural is written whole in each form, with the text around it. Generating the same catalog twice gives the
same bytes, and `generate` empties its folder first, so a key removed from the catalog does not stay
behind.

**The hooks.** Each app's build runs `generate` for its target, and no app keeps a copy of its table:

- **Apple**: the Xcode phase «Generate the Texts» (`apple/scripts/build-texts.sh`) of every target that shows text
  writes its platform's tables into the bundle's resources, and the code reads them through the generated `L10n`
  ([The Swift accessors](#the-swift-accessors)); on a failure Xcode shows every line of the generator after
  `error: assets/texts:`. In the apps that speak, the Mac's and the iPhone's, the same phase runs `spoken` and puts
  `spoken.json` at the bundle's root, with no `.lproj` of the voice's languages; the code reads it through the
  generated `Spoken`.
- **Android**: the Gradle task `generate<Variant>Texts` (`android/app/build.gradle.kts`) of every variant adds
  `values/strings.xml` and `values-es/strings.xml` to the variant's resources, under the build folder
  (`sources.res.addGeneratedSourceDirectory`), so each key is an ordinary `R.string` or `R.plurals` and a key that
  does not reach Android does not compile. The JVM tests that read texts get the same output. On a failure the build
  fails with every line of the generator after `assets/texts:`. Lint's `UnusedResources` does not look at generated
  resources, so a key Android does not use is `check`'s ([Unused keys](#unused-keys)). The voice's table is not an Android resource, so it adds no `values-<lang>`: the Gradle task
  `generateSpokenTable` (`android/core/voice/build.gradle.kts`) runs `spoken` into the Java resources of
  `:core:voice`, where `SpokenTable` reads `spoken.json` in the app and in the JVM tests, and the code names each
  phrase by its key (`"spoken_permission_read"`).
- **Desktop**: the Vite plugin `texts()` (`desktop/packages/texts/vite/texts.ts`) and the generated `keys.ts`
  ([The TypeScript keys](#the-typescript-keys)). The voice's table comes the same way: the plugin `spokenTexts()`, in
  the same file, runs `spoken` on every build and hands `spoken.json` to `@koe/voice` as the module
  `virtual:koe-spoken`, and the code names each phrase by its key in `spokenText(language, "spoken_…", …)`, whose
  types `keys.ts` gives too (`SpokenKey`, `SpokenArguments`). The voice's feasibility check in the crate `koe-voice`
  reads the test phrase from the same table: its `build.rs` runs `spoken` into the crate's `OUT_DIR`, so a broken
  catalog fails the crate's build too.

## Commands

Run them from anywhere in the repository (or pass `-repo <root>`), with any Go from 1.22 on:

```sh
cd assets/texts
go test ./...                                         # every rule, the golden outputs, the repository's catalog
go run ./cmd/texts check                              # check the catalog (the glossary included) and print the same-text report
go run ./cmd/texts check -target apple                # … and that the target's tables can be written
go run ./cmd/texts generate -target apple -out <dir>  # write a target; the folder is emptied first
go run ./cmd/texts engine -target apple -out <dir>    # write a target's engine table; the folder is emptied first
go run ./cmd/texts spoken -target apple -out <dir>    # write a target's table of the voice, spoken.json; the folder is emptied first
go run ./cmd/texts swift                              # write the Apple apps' accessors (L10n.swift, Spoken.swift)
go run ./cmd/texts swift -check                       # … or fail, naming the file, when one is out of date
go run ./cmd/texts typescript                         # write the desktop app's keys (keys.ts)
go run ./cmd/texts typescript -check                  # … or fail, naming the file, when it is out of date
```

- `check [-target apple|android|desktop]` checks every rule, among them that no key is unused, reading the apps'
  code ([Unused keys](#unused-keys)); with a target, also what only that target finds (two keys with the same Apple
  name), and of the unused keys only those of that app. The glossary is one of the rules. It prints the same-text
  report (`same text: …` and `same text without a reason: …`).
- `generate -target <target> -out <dir>` refuses a catalog that breaks a rule and writes the target in
  `<dir>`, removing what was there.
- `engine -target <target> -out <dir>` does the same with the target's engine table, and `spoken -target
  <target> -out <dir>` with its table of the voice.
- `check`, `generate` and `engine` read the engine's codes from `protocol/schema/koewire/texts.yaml`, or from the
  file of `-schema <texts.yaml>`.
- `swift [-check]` writes the Apple apps' accessors, `apple/Shared/Generated/L10n.swift`,
  `apple/macOS/Generated/L10n+Mac.swift` and `apple/Shared/Generated/Spoken.swift` (see [The Swift
  accessors](#the-swift-accessors)). With `-check` it
  writes nothing and exits 1, naming each file that is not what the catalog generates.
- `typescript [-check]` writes the desktop app's keys, `desktop/packages/texts/src/generated/keys.ts` (see [The
  TypeScript keys](#the-typescript-keys)). With `-check` it writes nothing and exits 1, naming the file when it is
  not what the catalog generates.

Exit status, for every command: `0` when everything is right, `1` when a rule breaks or a file cannot be
read or written (one line per problem, naming the file and the key), `2` when the arguments are wrong.

## The Swift accessors

The Apple apps read their texts only through `L10n`, which `swift` generates: one accessor per key that
reaches an Apple platform, named after the key in lowerCamelCase (`plan_status_needs_attention` is
`L10n.planStatusNeedsAttention`). A key without placeholders is a constant. One with placeholders is a
function whose arguments are labelled with their names and typed `String` or `Int`, in the order of their
declaration (`L10n.knowledgeDeleteTitle(title:)`). A plural is a function of an `Int`, and the build's
stringsdict picks the form. The documentation of each accessor is its English text.

- A key of every Apple platform goes in `apple/Shared/Generated/L10n.swift`; one of some of them goes there
  under their condition (`#if os(macOS) || os(iOS)`), so using it elsewhere does not compile.
- A key of the Mac alone (`["mac"]` or `["mac", "desktop"]`, such as buying) goes in
  `apple/macOS/Generated/L10n+Mac.swift`, which only the Mac app is built from: nothing of buying is in the
  sources of the phones.
- A key of no Apple platform, and the `system` area (Info.plist), have no accessor.
- Two keys with the same accessor are a problem naming both.
- The voice's phrases have their own accessors, in `apple/Shared/Generated/Spoken.swift`: one function per phrase
  that reaches an Apple platform, named after its key without `spoken_` (`spoken_permission_read_detail` is
  `Spoken.permissionReadDetail(detail:language:)`), with its arguments labelled by name and the voice's language
  last. It reads `spoken.json` through the hand-written `SpokenTable` (`apple/Shared/Texts/SpokenTable.swift`),
  which loads it from the bundle once and fills the arguments by name. A placeholder of the voice called
  `language` is a problem.

| Rule | Test |
|---|---|
| Name, labelled and typed arguments, plural over an `Int`, header | `TestSwiftAccessors` |
| A key's Apple platforms are its condition; the Mac's alone go in `L10n+Mac.swift`; `["desktop"]` has none | `TestSwiftPlatforms` |
| A keyword in backticks; two keys with one accessor fail | `TestSwiftNames` |
| `swift -check` names the file that is out of date and writes nothing | `TestSwiftStale`, `TestSwiftCheck` |
| The voice's accessors: name without `spoken_`, labelled arguments and the language, their condition, no `language` placeholder | `TestSwiftSpoken` |

## The TypeScript keys

The desktop app reads its texts only through `t(key, ...args)` of `@koe/texts`, whose types come from
`desktop/packages/texts/src/generated/keys.ts`, which `typescript` generates: the interface `TextArguments`, one
member per key that reaches the desktop with the tuple of its arguments, labelled with their names, in the order of
their declaration (a plural's argument is a `number`, any other a string or a number); `TextKey`, the union of those
keys; and `PLURAL_ARGUMENTS`, the position of the argument each plural is chosen by. So `t("no_such_key")`, a key of
another platform alone, or a call with an argument missing or extra does not compile (`tsc --noEmit`). The file is
versioned, with the license header and «Generated from assets/texts: do not edit» with its command, and
`typescript -check` (in the desktop's `text-catalog` step) fails while it is out of date. A key built from parts is
written as a literal map, or a template literal type whose every member is a key.

The table itself is not versioned: the Vite plugin `texts()` (`desktop/packages/texts/vite/texts.ts`) runs `generate
-target desktop` on every build, into a folder under the git-ignored `desktop/node_modules/.cache/koe-texts/` that it
removes once read, and hands it to the window as the module `virtual:koe-texts`, which `@koe/texts` reads whole. The
app's build, `vite` dev (which generates it again when `source/` changes) and the Vitest of every package load it; a
catalog that breaks a rule fails them with every line of the generator after `assets/texts:`, naming the file and the
key. `@koe/texts` picks a plural's form with `Intl.PluralRules` of the language, and falls back to the form `other`.

The voice's phrases have their types in the same file: `SpokenArguments`, one member per phrase of the area `spoken`
that reaches the desktop, with no argument or the object of its arguments by name, and `SpokenKey`, their union. So
`spokenText(language, "spoken_permission_read_detail", { detail })` of `@koe/voice` takes exactly what the phrase
fills, and the language is any code: a language of the voice, or another, which says the fallback.

| Rule | Test |
|---|---|
| A member per key of the desktop, its arguments labelled and typed, a plural's a number, the header | `TestTypeScriptKeys` |
| A member per phrase of the voice that reaches the desktop, with its arguments by name, and `SpokenKey` | `TestTypeScriptSpoken` |
| `typescript -check` names the file that is out of date and writes nothing | `TestTypeScriptCheck` |

## Unused keys

A key of the interface or of the voice is in use when the code an app ships names it, outside its tests and what is
generated. `check` decides it, in one place (`usage.go`), reading the repository: no app decides on its own which
key is left over, and the three apps' texts steps run this same `check`.

| App | Code it reads | A key is named by |
|---|---|---|
| Apple (the Mac, iOS, the watch and the widgets are one app) | the Swift of `apple/`, not `*Tests/`, `Generated/`, `scripts/` nor `third_party/` | `L10n.<accessor>`, the accessor `swift` gives the key ([The Swift accessors](#the-swift-accessors)), or the accessor alone inside an `extension L10n { … }`; `Spoken.<accessor>` for a phrase of the voice |
| Android | Kotlin, Java and XML of `src/main` in `android/app` and `android/core` | `R.string.<key>`, `R.plurals.<key>`, `@string/<key>` or `@plurals/<key>`; a phrase of the voice by its key, `"spoken_…"` |
| The desktop | TypeScript of `desktop/packages` and `desktop/app`, not tests (`test/`, `real/`, `testing/`, `*.test.*`), `generated/` nor the screenshots' harness (`app/screens`) | the key as a string literal: in `t(…)`, in `spokenText(…)` or in a literal map of keys |

- **A common key** (no `x-platforms`) is unused when no app names it. One app is enough: the others may not have
  built that screen yet.
- **A key with `x-platforms`** is unused when one of the apps it names does not name it: `x-platforms` then lies.
  The message names the app, and the fix is to use the key there or take that platform out of `x-platforms`.
- **No patterns nor prefixes.** A key put together from pieces (`` t(`status_${state}`) ``) names no key: a key
  chosen at run time is written whole, in a literal map (`{ running: "status_running", … }`).
- **Used with no code.** The keys of the `system` area are the Apple apps', which the generator writes into their
  `Info.plist`. A key with `x-loc-key` is the Apple apps' too: iOS looks it up by its name, the `loc-key` of an APNs
  alert another program sends (the push relay's `push_alert_fallback`); `x-loc-key` says which, and only a key that
  reaches iOS may have it.
- **The engine's codes** (`engine.<lang>.arb`) are not keys of the catalog: the engine sends them and the rule
  does not read them.

With `-target`, `check` judges that app alone: a common key no app names, and a key whose `x-platforms` names the
target's platforms that the target does not name. `go test` checks the repository's catalog for every app
(`TestRealUses`), so the texts step of each app fails on any unused key. The fix for an unused key is to remove it
from the catalog, in every language, with its same-text reasons and glossary exceptions; the generated accessors and
keys follow (`swift`, `typescript`).

On the desktop a key is any string literal with its exact text, so a one-word key (`close`) also counts as named
by a literal that is not a text (`kind: "close"`). The rule then misses that key's last use; it never reports a
used key.

## No copies

The Apple apps' tables are generated into each bundle when it builds, so `apple/` holds no table of texts of its
own: a `.strings`, `.stringsdict` or `.xcstrings` file there would be a second source the catalog does not see.
`check` fails naming each one (`TestNoCopiesInApp`, `TestCheckFailsOnATableInApp`). The one exception is
`ProjectIcons.strings`, the icons' names, which `assets/project-icons` generates and checks.

The desktop app's table is generated by its build too, so no package of `desktop/packages` holds a table of texts,
`texts/<name>.json`: `check` fails naming each one (`TestNoCopiesInDesktop`, `TestCheckFailsOnATableInDesktop`).
There is no exception: what the voice says is generated too (`spokenTexts()`), so a spoken table anywhere in
`desktop/packages` (`spoken.json`, or one per language) fails `check` as well.

The Android app's table is generated by its build too (`generate<Variant>Texts` in `android/app/build.gradle.kts`), so
no `res/values*/` folder of `android/` holds a `strings.xml`, nor another resource file with a `<string>`, `<plurals>`
or `<string-array>`: `check` fails naming each one (`TestNoCopiesInAndroid`, `TestCheckFailsOnATableInAndroid`). The
copy of Termux in `android/third_party/` keeps its own, as it came. There is no exception: what the voice says is
generated too (`generateSpokenTable` in `android/core/voice/build.gradle.kts`), so a spoken table in `android/`
(`spoken.json`, `spoken.<lang>.json`) fails `check` as well.

## Terminal messages

The `cli` area uses the same ARB files and named placeholders as the apps. Its keys start with
`cli_` and reach only the engine command. Run `go -C assets/texts run ./cmd/texts cli` from
the repository root to regenerate the Go table. Add `-check` to detect stale output without writing it.
