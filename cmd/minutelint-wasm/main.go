//go:build js && wasm

// Command minutelint-wasm is minutelint for the browser. It runs the same
// rules as the command-line tool on one workflow held in memory, so nothing
// has to leave the page.
//
// It sets one global JavaScript function:
//
//	minutelintCheck(source, path, hasDocs) -> string
//
// The result is what "minutelint --format json" prints for that file, or
// {"error": "..."} if the check itself failed.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"syscall/js"

	"github.com/kundan121/minutelint/internal/lint"
	"github.com/kundan121/minutelint/internal/report"
)

func check(source, path string, hasDocs bool) (out string) {
	defer func() {
		if r := recover(); r != nil {
			out = errorJSON(fmt.Sprint(r))
		}
	}()
	var b bytes.Buffer
	if err := report.JSON(&b, lint.CheckSource(path, []byte(source), hasDocs, nil)); err != nil {
		return errorJSON(err.Error())
	}
	return b.String()
}

func errorJSON(msg string) string {
	b, _ := json.Marshal(map[string]string{"error": msg})
	return string(b)
}

func main() {
	js.Global().Set("minutelintCheck", js.FuncOf(func(_ js.Value, args []js.Value) any {
		if len(args) != 3 {
			return errorJSON("minutelintCheck wants source, path and hasDocs")
		}
		return check(args[0].String(), args[1].String(), args[2].Bool())
	}))
	select {} // keep the function alive
}
