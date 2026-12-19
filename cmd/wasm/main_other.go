//go:build !(js && wasm)

// Command wasm is built for js/wasm; this host stub exists only so
// `go build ./...` and `go vet ./...` succeed on native platforms.
package main

func main() {}
