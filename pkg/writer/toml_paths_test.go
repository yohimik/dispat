package writer

import (
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

const (
	tomlPathTable           = "versions"
	tomlPathVersion         = "version"
	tomlPathExpectedVersion = "1.2.3"
	tomlPathStart           = 0
)

func TestTOMLIndexDoesNotTreatMultilineTextAsCatalogEntries(t *testing.T) {
	const versionLine = `'version' = "1.2.3" # real value`
	const header = `[versions]`
	const first = `description = """a "quote" and \"""`
	const last = `end"""" # comment`
	const hidden = `version="wrong"`
	const missing = "other"
	const invalid = `version = "`
	const invalidRewrite = "rewrite produced invalid TOML"
	lines := []string{header, first, hidden, last, versionLine}
	require.NoError(t, verifyTOML([]byte(strings.Join(lines, "\n"))))
	require.ErrorContains(t, verifyTOML([]byte(invalid)), invalidRewrite)
	index := buildTOMLIndex(append(lines, hidden))
	line, start, end, ok := catalogEntryValueSpan(index, lines, tomlPathTable, tomlPathVersion)
	require.True(t, ok)
	require.Equal(t, versionLine, lines[line])
	require.Equal(t, tomlPathExpectedVersion, lines[line][start:end])
	_, _, _, ok = catalogEntryValueSpan(index, lines, tomlPathTable, missing)
	require.False(t, ok)
}
func TestTOMLInlineSpansIgnoreNestedAndQuotedDecoys(t *testing.T) {
	const inline = `{ text = "a\", # =", deps = [{version="nested"}], 'version' = '1.2.3' }`
	const triple = `{description="""version='wrong'""", version="1.2.3"}`
	const comment = `key = "#\"#" # """`
	const preserved = `key = "#\"#" `
	const literal = `key = '#' # ignored`
	const kept = `key = '#' `
	const keyLine = `"key\"=part"="a\"b"`
	const key = `key\"=part`
	const value = `a\"b`
	for _, line := range []string{inline, triple} {
		start, end, ok := tomlInlineValueSpan(line, tomlPathStart, tomlPathVersion)
		require.True(t, ok)
		require.Equal(t, tomlPathExpectedVersion, line[start:end])
	}
	for _, line := range []string{"", "[]", "{", `{sub.version="nested"}`, `{version="""many"""}`, `{version=3}`, `{version= `, `{version="open}`} {
		_, _, ok := tomlInlineValueSpan(line, tomlPathStart, tomlPathVersion)
		require.False(t, ok, line)
	}
	var state tomlLineState
	require.Equal(t, preserved, state.maskStringContents(comment))
	require.Equal(t, kept, stripTOMLComment(literal))
	require.Equal(t, preserved, stripTOMLComment(comment))
	got, offset, ok := tomlKeyValue(keyLine)
	require.True(t, ok)
	require.Equal(t, key, got)
	start, end, ok := tomlQuotedSpan(keyLine, offset)
	require.True(t, ok)
	require.Equal(t, value, keyLine[start:end])
}
func TestTOMLDottedKeyRequiresCompleteComponents(t *testing.T) {
	const path = `lib . 'a.b' . "c\"d"`
	const second = "a.b"
	const third = `c"d`
	const first = "lib"
	parts, ok := parseTOMLDottedKeyParts(path)
	require.True(t, ok)
	require.Equal(t, []string{first, second, third}, parts)
	for _, bad := range []string{"", "lib.", "lib..v", `"unterminated`, `'open`, `"bad\q"`, `"lib" rest`, `''`} {
		_, ok := parseTOMLDottedKeyParts(bad)
		require.False(t, ok, bad)
	}
}
