//go:build js && wasm

// Run the CLI's stateless resolver inside a web worker. No filesystem or network calls.
package main

import (
	"encoding/json"
	"syscall/js"

	"github.com/rfc1180/englessias/internal/config"
	"github.com/rfc1180/englessias/internal/hooks"
	"github.com/rfc1180/englessias/internal/lexicon"
	"github.com/rfc1180/englessias/internal/matcher"
)

func main() {
	cfg := config.DefaultConfig()
	entries := lexicon.ParseTSV(js.Global().Get("glossaryText").String(), "glossary")
	if len(entries) == 0 {
		return
	}
	m := matcher.New(entries, cfg.Languages)
	js.Global().Set("lookupTerms", js.FuncOf(func(_ js.Value, args []js.Value) any {
		res := hooks.ResolvePromptStateless(args[0].String(), m, cfg.MaxHintsPerPrompt, cfg.MaxHintChars)
		b, _ := json.Marshal(res.MatchedTerms)
		return string(b)
	}))
	select {}
}
