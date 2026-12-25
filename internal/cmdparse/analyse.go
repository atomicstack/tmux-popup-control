package cmdparse

import (
	"slices"
	"strings"

	"github.com/atomicstack/tmux-popup-control/internal/shquote"
)

// Analyse inspects the user's partial command input and returns a
// CompletionContext describing what kind of value is expected at the cursor
// position (assumed to be at the end of input).
func Analyse(registry map[string]*CommandSchema, input string) CompletionContext {
	if input == "" {
		return CompletionContext{Kind: ContextCommandName}
	}

	trailingSpace := shquote.TrailingSpace(input)
	tokens := shquote.Fields(input)

	if len(tokens) == 0 {
		return CompletionContext{Kind: ContextCommandName}
	}

	// single token, no trailing space — user is still typing the command name
	if len(tokens) == 1 && !trailingSpace {
		return CompletionContext{Kind: ContextCommandName, Prefix: tokens[0]}
	}

	// look up the command in the registry
	schema, ok := registry[tokens[0]]
	if !ok {
		return CompletionContext{Kind: ContextNone}
	}

	w := &tokenWalk{schema: schema, tokens: tokens, trailingSpace: trailingSpace, i: 1}
	for w.i < len(tokens) {
		if ctx, done := w.step(); done {
			return ctx
		}
	}
	return w.afterLastToken()
}

// tokenWalk is Analyse's position in the tokens after the command name.
type tokenWalk struct {
	schema        *CommandSchema
	tokens        []string
	trailingSpace bool
	i             int

	flagsUsed     []rune
	posIndex      int  // how many positional args are consumed
	inPositionals bool // true once a non-flag token has been seen
	flagsEnded    bool // true after the explicit -- terminator
}

// typing reports whether token i is the one the user is still typing: the
// last one, with no space after it.
func (w *tokenWalk) typing(i int) bool {
	return i == len(w.tokens)-1 && !w.trailingSpace
}

func (w *tokenWalk) result(kind ContextKind, argType, prefix string) (CompletionContext, bool) {
	return CompletionContext{Kind: kind, ArgType: argType, Prefix: prefix, FlagsUsed: w.flagsUsed}, true
}

// step consumes the token at w.i (and a flag's value, if it takes one). It
// reports done with the context when that token is the one being typed.
func (w *tokenWalk) step() (CompletionContext, bool) {
	tok := w.tokens[w.i]
	typing := w.typing(w.i)
	switch {
	case !w.flagsEnded && tok == "--":
		// Completion must not append a positional directly to the terminator.
		if typing {
			return w.result(ContextNone, "", "")
		}
		w.flagsEnded = true
		w.inPositionals = true
		w.i++
		return CompletionContext{}, false
	case !w.flagsEnded && strings.HasPrefix(tok, "-") && (len(tok) > 1 || typing):
		if typing {
			return w.result(ContextFlagName, "", tok)
		}
		return w.flag(rune(tok[1]))
	}
	return w.positional(tok, typing)
}

// flag consumes a fully typed flag and, when it takes one, its value.
func (w *tokenWalk) flag(flag rune) (CompletionContext, bool) {
	w.flagsUsed = append(w.flagsUsed, flag)
	w.i++ // past the flag token
	if !SchemaHasArgFlag(w.schema, flag) {
		return CompletionContext{}, false
	}
	hasNext := w.i < len(w.tokens)
	next := ""
	if hasNext {
		next = w.tokens[w.i]
	}
	switch {
	case FlagValueTokens(w.schema, flag, next, hasNext) == 0:
		// An optional-value flag with no value is complete on its own;
		// whatever follows is analysed in its own right.
		return CompletionContext{}, false
	case !hasNext:
		// The flag ends the input, followed by a space: its value is next.
		return w.result(ContextFlagValue, schemaArgFlagType(w.schema, flag), "")
	case w.typing(w.i):
		return w.result(ContextFlagValue, schemaArgFlagType(w.schema, flag), next)
	}
	w.i++ // value fully typed
	return CompletionContext{}, false
}

// positional consumes a positional argument.
func (w *tokenWalk) positional(tok string, typing bool) (CompletionContext, bool) {
	w.inPositionals = true
	pos := PositionalAt(w.schema, w.posIndex)
	if typing {
		if pos != nil {
			return w.result(ContextPositionalValue, pos.Name, tok)
		}
		return w.result(ContextNone, "", "")
	}
	if pos != nil && !pos.Variadic {
		w.posIndex++
	}
	w.i++
	return CompletionContext{}, false
}

// afterLastToken says what comes next once every token is consumed and the
// input ends in a space.
func (w *tokenWalk) afterLastToken() CompletionContext {
	// Flags are offered only until the positionals start.
	if !w.inPositionals && hasUnusedFlags(w.schema, w.flagsUsed) {
		return CompletionContext{Kind: ContextFlagName, FlagsUsed: w.flagsUsed}
	}
	if pos := PositionalAt(w.schema, w.posIndex); pos != nil {
		return CompletionContext{Kind: ContextPositionalValue, ArgType: pos.Name, FlagsUsed: w.flagsUsed}
	}
	return CompletionContext{Kind: ContextNone, FlagsUsed: w.flagsUsed}
}

// SchemaHasArgFlag reports whether the schema defines flag as an arg-taking flag.
func SchemaHasArgFlag(schema *CommandSchema, flag rune) bool {
	return slices.ContainsFunc(schema.ArgFlags, func(af ArgFlagDef) bool {
		return af.Short == flag
	})
}

// schemaArgFlagType returns the argument type string for the given arg flag.
func schemaArgFlagType(schema *CommandSchema, flag rune) string {
	for _, af := range schema.ArgFlags {
		if af.Short == flag {
			return af.ArgType
		}
	}
	return ""
}

// hasUnusedFlags reports whether the schema has any flags (bool or arg) not yet
// present in the used set.
func hasUnusedFlags(schema *CommandSchema, used []rune) bool {
	usedSet := make(map[rune]bool, len(used))
	for _, r := range used {
		usedSet[r] = true
	}

	return slices.ContainsFunc(schema.OrderedFlags(), func(flag FlagDef) bool {
		return flag.Repeatable || !usedSet[flag.Short]
	})
}

// PositionalAt returns the positional definition at the given index, or nil if
// out of range. For variadic positionals, the last one is returned for any
// index beyond the list.
func PositionalAt(schema *CommandSchema, index int) *PositionalDef {
	if len(schema.Positionals) == 0 {
		return nil
	}
	if index < len(schema.Positionals) {
		return &schema.Positionals[index]
	}
	last := &schema.Positionals[len(schema.Positionals)-1]
	if last.Variadic {
		return last
	}
	return nil
}
