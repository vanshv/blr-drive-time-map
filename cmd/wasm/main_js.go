//go:build js && wasm

// Command wasm is the browser WebAssembly entry point for the drive-time
// engine. It registers blrInit and blrQuery synchronously on the JS global
// object, then blocks forever so the Go runtime stays available to JS calls.
//
// To stay under the 3 MB T09 wasm gate it avoids encoding/json and the full
// core/model package; see json.go.
package main

import (
	"fmt"
	"math"
	"syscall/js"

	"blr-drive-time-map/core/graph"
	"blr-drive-time-map/core/query"
)

var (
	engine  *query.Engine
	initFn  js.Func
	queryFn js.Func
)

func guard(label string, ret *any) {
	if r := recover(); r != nil {
		*ret = errorJSON(fmt.Sprintf("%s: %v", label, r))
	}
}

// blrInit(graphBytes Uint8Array, modelJSON string, venuesJSON string)
// returns {"ok":true,"nodes":N,"edges":M} or {"ok":false,"error":"..."}.
func blrInit(this js.Value, args []js.Value) (ret any) {
	defer guard("blrInit", &ret)

	if len(args) != 3 {
		return errorJSON("blrInit expects graphBytes Uint8Array, modelJSON string, venuesJSON string")
	}
	if args[0].Type() != js.TypeObject {
		return errorJSON("blrInit: graphBytes must be a Uint8Array")
	}
	if args[1].Type() != js.TypeString || args[2].Type() != js.TypeString {
		return errorJSON("blrInit: modelJSON and venuesJSON must be strings")
	}
	byteLen := args[0].Get("byteLength")
	if byteLen.Type() != js.TypeNumber {
		return errorJSON("blrInit: graphBytes must be a Uint8Array")
	}
	n := byteLen.Int()
	if n <= 0 {
		return errorJSON("blrInit: graphBytes is empty")
	}
	data := make([]byte, n)
	if copied := js.CopyBytesToGo(data, args[0]); copied != n {
		return errorJSON(fmt.Sprintf("blrInit: copied %d of %d graph bytes (expected Uint8Array)", copied, n))
	}

	g, err := graph.LoadBytes(data)
	if err != nil {
		return errorJSON("blrInit: " + err.Error())
	}
	rates, err := parseModelRates([]byte(args[1].String()))
	if err != nil {
		return errorJSON("blrInit: " + err.Error())
	}
	venues, err := parseVenues([]byte(args[2].String()))
	if err != nil {
		return errorJSON("blrInit: " + err.Error())
	}
	eng, err := query.NewEngine(g, rates, venues)
	if err != nil {
		return errorJSON("blrInit: " + err.Error())
	}
	engine = eng
	return initOKJSON(g.NumNodes(), g.NumEdges())
}

// blrQuery(pointsJSON string, minutes int)
// returns {"ok":true,"result":{features,places,meta}} or
// {"ok":false,"error":"..."}.
func blrQuery(this js.Value, args []js.Value) (ret any) {
	defer guard("blrQuery", &ret)

	if len(args) != 2 {
		return errorJSON("blrQuery expects pointsJSON string and minutes number")
	}
	if args[0].Type() != js.TypeString {
		return errorJSON("blrQuery: pointsJSON must be a string")
	}
	if args[1].Type() != js.TypeNumber {
		return errorJSON("blrQuery: minutes must be a number")
	}
	if engine == nil {
		return errorJSON("blrQuery: engine is not initialized")
	}
	minutesF := args[1].Float()
	if math.IsNaN(minutesF) || math.IsInf(minutesF, 0) || minutesF != math.Trunc(minutesF) || minutesF < 1 || minutesF > 120 {
		return errorJSON(fmt.Sprintf("blrQuery: minutes must be an integer between 1 and 120, got %v", minutesF))
	}
	points, err := parsePoints([]byte(args[0].String()))
	if err != nil {
		return errorJSON("blrQuery: " + err.Error())
	}
	res, err := engine.Query(points, int(minutesF))
	if err != nil {
		return errorJSON("blrQuery: " + err.Error())
	}
	return queryResultJSON(&res)
}

func main() {
	initFn = js.FuncOf(blrInit)
	queryFn = js.FuncOf(blrQuery)
	js.Global().Set("blrInit", initFn)
	js.Global().Set("blrQuery", queryFn)
	select {}
}
