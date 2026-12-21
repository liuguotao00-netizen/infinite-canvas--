package main

import (
	"os"
	"path/filepath"

	"mfncanvas/internal/modules/canvas/contract"
)

func main() {
	// go generate runs with cwd = internal/modules/canvas/contract
	path := filepath.Join("..", "..", "..", "..", "web", "src", "features", "canvas", "lib", "generation-contract.generated.ts")
	if err := os.WriteFile(path, []byte(contract.TypeScriptDeclaration()), 0644); err != nil {
		panic(err)
	}
}
