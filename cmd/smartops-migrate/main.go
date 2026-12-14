package main

import (
	"context"
	"fmt"
	"os"

	"github.com/router-for-me/CLIProxyAPI/v8/internal/smartops"
)

func main() {
	if err := smartops.Migrate(context.Background()); err != nil {
		fmt.Fprintf(os.Stderr, "Smart Ops migration failed (%T). Check the dedicated DSN and database permissions.\n", err)
		os.Exit(1)
	}
	fmt.Println("Smart Ops schema ready")
}
