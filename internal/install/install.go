package install

import (
	"agentkit/internal/skillselection"
)

type Request struct {
	KitRoot    string
	GlobalRoot string
	ProjectDir string
	DryRun     bool
	Skills     *skillselection.Selection
}

type Installer interface {
	Install(Request) (Result, error)
}

type Preview struct {
	Agents int
	Skills int
}

type Result struct {
	DryRun          bool
	Description     string
	Preview         Preview
	SkippedLines    []string
	Warnings        []string
	DryRunNotes     []string
	Written         int
	Backups         int
	Complete        bool
	CompletionLines []string
	PartialLines    []string
}

type Error struct {
	Prefix  string
	Cause   error
	Details []string
}

func (e *Error) Error() string {
	return e.Cause.Error()
}

func (e *Error) Unwrap() error {
	return e.Cause
}
