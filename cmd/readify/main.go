// Command readify is a fast desktop PDF reader.
//
// Usage: readify [file.pdf]
package main

import (
	"log"
	"os"

	"gioui.org/app"

	"github.com/sneto/reader/internal/ui"
)

func main() {
	path := ""
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	go func() {
		if err := ui.Run(path); err != nil {
			log.Fatal(err)
		}
		os.Exit(0)
	}()
	app.Main()
}
