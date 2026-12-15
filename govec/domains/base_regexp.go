package domains

// Domain "base", Go `regexp` / `regexp/syntax` vectors (appended at the end; earlier records
// unchanged). Covers Go 1.25.12 parser error messages, syntax acceptance/rejection boundaries
// (including Rust-only syntax Go rejects), ASCII Perl/POSIX classes, Unicode \p{...} categories
// and scripts, non-ASCII SimpleFold, (?i)/(?-i)/(?m)/(?s)/(?U), \Q..\E, empty-match advancement,
// leftmost-first captures (including duplicate named captures), surrogates, and invalid UTF-8
// haystacks.

import (
	"encoding/json"
	"regexp"

	"github.com/dulao5/tidb-rs-tracker/govec/vec"
)

func init() {
	baseCoverage["regexp"] = vec.Coverage{Min: 300}
}

func baseExecRegexp(args []json.RawMessage) (any, error) {
	pat := string(arg[vec.GoString](args, 0))
	hay := []byte(arg[vec.GoString](args, 1))
	re, err := regexp.Compile(pat)
	if err != nil {
		return map[string]any{"err": vec.GoString(err.Error())}, nil
	}
	find := re.FindIndex(hay)
	findAll := re.FindAllIndex(hay, -1)
	if findAll == nil {
		findAll = [][]int{}
	}
	sub := re.FindSubmatchIndex(hay)
	subAll := re.FindAllSubmatchIndex(hay, -1)
	if subAll == nil {
		subAll = [][]int{}
	}
	return map[string]any{
		"match":      re.Match(hay),
		"num_subexp": re.NumSubexp(),
		"names":      re.SubexpNames(),
		"find":       find,
		"find_all":   findAll,
		"sub":        sub,
		"sub_all":    subAll,
	}, nil
}

func baseGenerateRegexp(g *vec.Gen) {
	// 1. Parse errors and Rust-only syntax Go rejects (exact Go `error parsing regexp: ...` text).
	errPatterns := []string{
		"[",
		"[abc",
		"[z-a]",
		"[a-Z]",
		"[[:bogus:]]",
		"[[:alpha",
		"(",
		"((a)",
		")",
		"a)",
		"\\",
		`\C`,
		`\1`,
		`\7`,
		`\8`,
		`\9`,
		`\q`,
		`\b` + "x", // valid; keep invalid class \b below
		`[\b]`,
		`\x`,
		`\x1`,
		`\x1g`,
		`\x{}`,
		`\x{110000}`,
		`\x{xyz}`,
		`\x{41`,
		`\p`,
		`\P`,
		`\p{`,
		`\p{}`,
		`\p{Bogus}`,
		`\p{^Bogus}`,
		`\pZ` + "x", // valid; contrast with \pQ
		`\pQ`,
		"*",
		"+",
		"?",
		"(*)",
		"(|+)",
		"a**",
		"a++",
		"a??",
		"a*+",
		"a{2}*",
		"a{10,2}",
		"a{1001}",
		"a{1,1001}",
		"a{999999999}",
		"(a{40}){30}",
		"((a{11}){11}){11}",
		"(?P<",
		"(?P<>a)",
		"(?P<a",
		"(?P<a-b>x)",
		"(?<",
		"(?<>a)",
		"(?<a",
		"(?<a-b>x)",
		"(?)",
		"(?-)",
		"(?-:a)",
		"(?--i)a",
		"(?i-s-m)a",
		"(?x)a",
		"(?-x)a",
		"(?R)a",
		"(?u)a",
		"(?-u)a",
		"(?=a)",
		"(?!a)",
		"(?<=a)",
		"(?<!a)",
		`\b{start}a`,
		`\b{end}a`,
		`\<a\>`,
		`\p{Lu`,
		`\p{^}`,
		`\p{Anatolian_Hieroglyphs}`,
		`\p{Old_Turkic}`,
		"\xff",
		"a\xc3\x28b",
		"(?P<\xff>a)",
		`\p{` + "\xff" + `}`,
		`\Q` + "\xff" + `\E`,
	}
	for _, pat := range errPatterns {
		g.Add("sys/regexp/err", "regexp", vec.GoString(pat), vec.GoString("abc"))
	}

	// 2. ASCII Perl/POSIX classes vs Unicode inputs, with and without (?i).
	classPats := []string{
		`\w+`, `\W+`, `\d+`, `\D+`, `\s+`, `\S+`, `\ba\b`, `\Ba\B`, `\b你\b`,
		`(?i)\w+`, `(?i)\W+`, `(?i)\d+`, `(?i)\s+`,
		`[[:alnum:]]+`, `[[:alpha:]]+`, `[[:^alpha:]]+`, `[[:ascii:]]+`,
		`[[:blank:]]+`, `[[:cntrl:]]+`, `[[:digit:]]+`, `[[:graph:]]+`,
		`[[:lower:]]+`, `[[:print:]]+`, `[[:punct:]]+`, `[[:space:]]+`,
		`[[:upper:]]+`, `[[:word:]]+`, `[[:xdigit:]]+`,
		`(?i)[[:alpha:]]+`, `(?i)[[:lower:]]+`, `(?i)[[:upper:]]+`, `(?i)[[:ascii:]]+`,
	}
	classHays := []string{
		"abc_123 !@#\t\n\r\f\v",
		"你a好",
		"٠١٢345",
		"a\u00a0b",
		"ſKsSkK",
	}
	for _, pat := range classPats {
		for _, hay := range classHays {
			g.Add("sys/regexp/class", "regexp", vec.GoString(pat), vec.GoString(hay))
		}
	}

	// 3. Unicode \p{...} / \P{...} categories, aliases, scripts, and fold tables.
	uniPats := []string{
		`\pL+`, `\p{Lu}+`, `\p{Ll}+`, `\p{LC}+`, `\p{Lc}+`, `\p{Nd}+`,
		`\p{Han}+`, `\p{Greek}+`, `\p{Cyrillic}+`, `\p{Latin}+`,
		`\p{Any}+`, `\p{Assigned}+`, `\p{ASCII}+`, `\p{^Han}+`, `\P{^Han}+`,
		`\p{Uppercase_Letter}+`, `\p{upper_case_letter}+`, `\p{Decimal_Number}+`,
		`(?i)\p{Lu}+`, `(?i)\p{Ll}+`, `(?i)\p{ASCII}+`, `(?i)\p{Greek}+`, `(?i)\p{Latin}+`,
	}
	uniHays := []string{
		"AbC123中文ΔδΣσςДдſK",
		"٠١٢",
	}
	for _, pat := range uniPats {
		for _, hay := range uniHays {
			g.Add("sys/regexp/unicode", "regexp", vec.GoString(pat), vec.GoString(hay))
		}
	}

	// 4. Flags (?i)/(?-i)/(?ii)/(?m)/(?s)/(?U), scoped groups, (?P<1>a), duplicate names, \Q..\E.
	flagCases := [][2]string{
		{"(?ii)a", "A"},
		{"(?i-i)a", "A"},
		{"(?-i)(?i)a", "A"},
		{"(?i)(?-i)a", "A"},
		{"(?i:a)b", "Ab"},
		{"(?i:a)b", "AB"},
		{"(?i)(?-i:a)b", "aB"},
		{"(?i)(?-i:a)b", "AB"},
		{"(?i)ä", "Ä"},
		{"(?i)ß", "ss"},
		{"(?i)ſ", "S"},
		{"(?i)K", "k"},
		{"(?i)σ", "Σς"},
		{"(?i)İ", "i"},
		{"(?i)Ⰰ", "ⰰ"},
		{"(?i)\U00010400", "\U00010428"}, // Deseret
		{"(?i)\U0001e900", "\U0001e922"}, // Adlam (near maxFold)
		{"(?m)^b$", "a\nb\nc"},
		{"(?-m)^b$", "a\nb\nc"},
		{"(?m)\\Ab\\z", "a\nb\nc"},
		{"(?s)a.b", "a\nb"},
		{"(?-s)a.b", "a\nb"},
		{"(?U)a+", "aaaa"},
		{"(?U)a+?", "aaaa"},
		{"(?P<1>a)", "a"},
		{"(?<name>a)(?P<other>b)", "ab"},
		{"(?P<a>x)(?P<a>y)", "xy"},
		{`\Qa.b*+[\E`, "a.b*+["},
		{`\Qa.b*+[\E`, "axb"},
		{`\Qabc`, "abc"},
		{`\Q\E`, "abc"},
		{`(?i)\Qa.B\E`, "A.b"},
		{`a{0}b`, "b"},
		{`(a){0}b`, "b"},
		{`(a){0}(b)`, "b"},
		{`(a)(b){0}`, "a"},
		{`a{0,0}b`, "b"},
		{`[a-]`, "-"},
		{`[]a]`, "]"},
		{`[^]a]`, "b"},
		{`\012`, "\n"},
		{`\101`, "A"},
		{`\x41\x{42}`, "AB"},
		{`\a\f\n\r\t\v`, "\a\f\n\r\t\v"},
		{`\_\.`, "_."},
		{`a{x}`, "a{x}"},
		{`a{01}`, "a{01}"},
		{`abc|abd|aef|bcx|bcy`, "aef"},
		{`[a-z]1|[a-z]2`, "k2"},
		{`a|b|c|d`, "c"},
		{`||a`, "a"},
	}
	for _, tc := range flagCases {
		g.Add("sys/regexp/flags", "regexp", vec.GoString(tc[0]), vec.GoString(tc[1]))
	}

	// Extra stress edges: trailing \n with (?m)/(?-m)/^/$/\A/\z, (?i) negated classes,
	// octals, escaped metachars, leading '-' in class, \p{C}/\p{Cn}/\p{Cs}, nested repeats.
	extraCases := [][2]string{
		{"(?m)^$", "\n"},
		{"(?m)^$", "a\n\nb"},
		{"(?-m)^$", "\n"},
		{"(?m)a$", "a\n"},
		{"(?-m)a$", "a\n"},
		{"(?m)a\\z", "a\n"},
		{"(?i)[^a]", "A"},
		{"(?i)[^a]", "b"},
		{"(?i)[\\w]+", "aBc_123ſK你"},
		{"(?i)[\\W]+", "aBc_123ſK你"},
		{"(?i)[a-z]+", "AbCſK"},
		{"[-a]", "-"},
		{`[[a-z]--[m]]`, "a"},
		{`[[a-z]--[m]]`, "m"},
		{`[a-z&&[^m]]`, "a"},
		{`[a-z&&[^m]]`, "m"},
		{`\pL{100}`, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
		// Alternation quantified-prefix leftmost-first parity (Go parse_test.go:211;
		// prevents regex-syntax Hir::alternation lift_common_prefix from shifting spans).
		{`a.*?c|a.*?b`, "abc"},
		{`.*?c|.*?b`, "abc"},
		{`a(?:.*c|.*b)`, "abcb"},
		{`(a)(.*?c)|(a)(.*?b)`, "abc"},
		{`(a)(.*c)|(a)(.*b)`, "abcb"},
		{`(a.*?c|a.*?b)(d)`, "abcd"},
		{`((a)|b){0}(c)`, "c"},
		{"[-a]", "a"},
		{"[^-a]", "-"},
		{"[^-a]", "b"},
		{`\0\00\000\077\377\777`, "\x00\x00\x00?\u00ff\u01ff"},
		{`\\\[\]\^\$\.\*\+\?\(\)\|\{\}\-`, `\\[]^$.*+?()|{}-`[1:]},
		{`\p{Cn}+`, "a\u0378b"},
		{`\p{Cs}+`, "abc"},
		{`\p{C}+`, "a\x00\x1fb"},
		{"(a){1,3}", "aaaaa"},
		{"(a){1,3}?", "aaaaa"},
		{"((a|b)+){2}", "abba"},
		{"(?:a|ab)(?:c|bc)", "abc"},
		{"(?i)(?:a|ab)(?:c|bc)", "ABC"},
	}
	for _, tc := range extraCases {
		g.Add("sys/regexp/extra", "regexp", vec.GoString(tc[0]), vec.GoString(tc[1]))
	}

	// 5. Empty matches, leftmost-first alternation, non-greedy, submatches.
	emptyPats := []string{
		"",
		"^$",
		"a*",
		"a*?",
		"^|$",
		"^|a*",
		"(a|ab)",
		"(ab|a)",
		"(a*)(b?)",
		"()a|b()",
		"(x)?y",
	}
	emptyHays := []string{
		"",
		"a",
		"ab",
		"aaab",
		"中a",
		"a\nb",
	}
	for _, pat := range emptyPats {
		for _, hay := range emptyHays {
			g.Add("sys/regexp/empty", "regexp", vec.GoString(pat), vec.GoString(hay))
		}
	}

	// 6. Invalid UTF-8 haystacks and surrogate code points in patterns.
	binPats := []string{
		".",
		"(?s).+",
		"[^a]",
		`\x{FFFD}`,
		`\xff`,
		`\b`,
		"a.*b",
		`\x{D800}`,
		`[\x{D7FF}-\x{E000}]`,
	}
	binHays := []string{
		"\xff",
		"a\xffb",
		"\xc3\x28",
		"\xed\xa0\x80",
		"\xc3\xbf",
		"\xef\xbf\xbd",
	}
	for _, pat := range binPats {
		for _, hay := range binHays {
			g.Add("sys/regexp/bin", "regexp", vec.GoString(pat), vec.GoString(hay))
		}
	}
}
