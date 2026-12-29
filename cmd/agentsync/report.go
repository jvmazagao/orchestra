package main

import (
	"fmt"
	"io"
)

func printPreview(w io.Writer, agents, skills int, root string) {
	fmt.Fprintf(w, "%d agents and %d skills will be written to %s; replaced files are backed up first\n", agents, skills, root)
}

func printCounts(w io.Writer, written, backups int, root string) {
	fmt.Fprintf(w, "%d files written, %d backups kept under %s\n", written, backups, root)
}

func printWarnings(w io.Writer, warnings []string) {
	for _, warning := range warnings {
		fmt.Fprintf(w, "warning: %s\n", warning)
	}
}
