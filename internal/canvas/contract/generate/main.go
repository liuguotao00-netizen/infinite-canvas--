package main

import (
	"os"
	"path/filepath"

	"mfncanvas/internal/canvas/contract"
)

func main() {
	// go generate runs with cwd = internal/canvas/contract
	path := filepath.Join("..", "..", "..", "web", "src", "lib", "canvas", "generation-contract.generated.ts")
	if err := os.WriteFile(path, []byte(contract.TypeScriptDeclaration()), 0644); err != nil {
		panic(err)
	}
}
