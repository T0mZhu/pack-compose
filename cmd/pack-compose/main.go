package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/pack-compose/pack-compose/cmd/pack-compose/commands"
)

func main() {
	err := commands.Execute()
	if err == nil {
		return
	}
	if errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "interrupted")
		os.Exit(130)
	}
	fmt.Fprintf(os.Stderr, "Error: %v\n", err)
	os.Exit(1)
}
