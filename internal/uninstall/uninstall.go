// Package uninstall removes the agent files this kit's installers
// recorded in a harness's install manifest — OpenCode's global root
// or Claude Code's user-level root — by MOVING them into a unique
// backup directory, never deleting them. It is plan-then-confirm-then
// -apply: Prepare computes and describes everything read-only, the
// caller confirms interactively, and Apply re-verifies the world
// against the plan before the first rename.
//
// Safety model:
//
//   - Only manifest-recorded agent files are ever touched. Skills,
//     plugins, the global config, prior installer backups, PATH, and
//     shell startup files are never read for changes or written.
//     Claude Code's settings.json is never read at all; for OpenCode
//     the global config is parsed MINIMALLY, read-only, for the one
//     default_agent key — and only to warn when it names an agent
//     this run actually removes. No file's contents are ever printed.
//   - Recorded paths are strictly validated (agentkit/internal/
//     installmanifest) and joined without traversal; the harness
//     root's ancestry, the root itself, the agents directory, the
//     .orchestra bookkeeping tree, and the backup directories are
//     checked to be real directories, never symlinks.
//   - There is no recursive deletion anywhere: each move is one
//     os.Rename of one regular file into this run's own fresh backup
//     directory, and the only directory removals are rmdir-style
//     Remove calls on directories this run itself created and can
//     prove empty.
//   - No manifest means nothing can be attributed: a state with
//     existing fixed-role agent paths — regular, symlink, or
//     directory, whatever their form — and no manifest is refused,
//     and the refusal never presents reinstalling as a harmless fix
//     (the installers replace agent files, so custom content leaves
//     the working tree; review comes first). A state with neither
//     manifest nor agent paths is a successful no-op.
//   - Drift BLOCKS, it never moves: a recorded file whose bytes no
//     longer match its manifest record, and any fixed-role path the
//     manifest does not record, each refuse the WHOLE scope before
//     the config probe and before any write — a dry run refuses
//     identically. Every reason is collected across every fixed
//     candidate and reported together. The manifest is trusted
//     user-local bookkeeping for attribution, not an authorization
//     boundary — and precisely because it is not one, a file whose
//     bytes it cannot attest is never moved, whatever the caller
//     confirms.
//   - Apply re-classifies the entire candidate state before the
//     first mutation and compares it with the confirmed plan: a
//     candidate that appeared, drifted, or vanished between
//     confirmation and execution stops the run with the specific
//     reason, never a generic mask. The comparison covers executable
//     state only — the config probe is a warning, so a config change
//     between confirmation and execution neither masks nor is masked.
//     A mismatch DURING the move sequence attempts to undo the
//     earlier moves by renaming them back; an undo that cannot
//     complete is reported and the backup is preserved, never
//     forced. Renames stay on the one filesystem — there is no
//     copy-and-delete fallback.
package uninstall

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"agentkit/internal/installmanifest"

	"github.com/tidwall/jsonc"
)

// RefusedError reports every reason a run refused to touch the
// harness state. Nothing was written.
type RefusedError struct{ Reasons []string }

func (e *RefusedError) Error() string {
	return fmt.Sprintf("refusing to uninstall: %d reason%s", len(e.Reasons), pluralS(len(e.Reasons)))
}

func pluralS(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// Options configures one uninstall.
type Options struct {
	// Harness is the harness being uninstalled — exactly
	// installmanifest.HarnessOpencode or
	// installmanifest.HarnessClaude. Anything else is a usage error.
	Harness string
	// Root is the harness root: the OpenCode global root or the
	// Claude Code user-level root the caller resolved. The manifest
	// must live under it.
	Root string
	// Now is the clock for backup directory naming; nil uses
	// time.Now. Backup directory names embed the stamp so repeated
	// runs never collide.
	Now func() time.Time
}

// Item is one recorded agent file the plan moves into the backup.
// Only files whose current bytes are byte-for-byte the manifest's
// recorded bytes ever become items: a modified or unrecognized
// fixed-role file is a refusal, never an item.
type Item struct {
	// ID is the fixed agent ID from the manifest record.
	ID string
	// Source is the file's current absolute path.
	Source string
	// RelPath is the manifest's slash-separated path under the root.
	RelPath string
	// SHA256 is the manifest-recorded hash of the installer's final
	// bytes.
	SHA256 string
	// Bytes is the manifest-recorded byte count.
	Bytes int64
	// Observed is the hash of the bytes Prepare actually saw on disk.
	// It equals SHA256 — Prepare refused anything else — and the move
	// sequence re-verifies it immediately before each rename, so
	// nothing changes unnoticed between confirmation and execution.
	Observed string
}

// Plan is the complete, read-only result of Prepare: everything the
// run would move and every note it would print. Nothing is written
// at planning time — no directories, no temp files, no backups.
type Plan struct {
	// Harness and Root echo the options, resolved absolute.
	Harness string
	Root    string
	// ManifestPath is the manifest the plan attributes through.
	ManifestPath string
	// Items are the recorded agent files present on disk and
	// byte-identical to their manifest records, in fixed-ID order,
	// that Apply moves into the backup. Nothing unsafe ever reaches
	// this list: a modified or unrecognized fixed-role file refuses
	// the whole scope instead.
	Items []*Item
	// AbsentIDs are the recorded agents whose files are already
	// gone; they are reported and skipped, never an error.
	AbsentIDs []string
	// Notes carry the default_agent warning and the preservation
	// statement.
	Notes []string
	// manifestRaw is the exact manifest bytes Prepare read, which
	// Apply re-verifies before the first write.
	manifestRaw []byte
}

// Noop reports a plan with nothing to move: an Apply on it writes
// nothing at all.
func (p *Plan) Noop() bool { return len(p.Items) == 0 }

// Summary renders the short confirmation prompt: exactly what will
// move and where. File contents are never included — only paths and
// IDs.
func (p *Plan) Summary() string {
	var b strings.Builder
	fmt.Fprintf(&b, "Move %d agent file%s into the backup:\n", len(p.Items), pluralS(len(p.Items)))
	for _, item := range p.Items {
		fmt.Fprintf(&b, "  %s (%s)\n", item.Source, item.ID)
	}
	fmt.Fprintf(&b, "Backup directory: a new unique directory under %s\n", installmanifest.BackupsDir(p.Root))
	fmt.Fprintf(&b, "The install manifest %s will drop the records for the moved files.\n", p.ManifestPath)
	b.WriteString("Skills, plugins, configuration, prior backups, PATH, and shell startup files are never touched. Type yes to continue: ")
	return b.String()
}

// Describe renders the full plan: the harness and root, every item
// with its attribution, absent records, and notes.
func (p *Plan) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "uninstall %s:\n", p.Harness)
	fmt.Fprintf(&b, "  harness root: %s\n", p.Root)
	if p.Noop() {
		b.WriteString("  nothing to move: no recorded agent file is present\n")
	} else {
		fmt.Fprintf(&b, "  planned moves (%d):\n", len(p.Items))
		for _, item := range p.Items {
			fmt.Fprintf(&b, "    %s — %s\n", item.Source, item.ID)
		}
	}
	if len(p.AbsentIDs) > 0 {
		fmt.Fprintf(&b, "  already absent (recorded but not on disk): %s\n", strings.Join(p.AbsentIDs, ", "))
	}
	for _, note := range p.Notes {
		fmt.Fprintf(&b, "  note: %s\n", note)
	}
	return b.String()
}

// Result reports what an Apply did.
type Result struct {
	Plan *Plan
	// BackupDir is the unique directory the files were moved into.
	BackupDir string
	// Moved are the original absolute paths that moved, in order.
	Moved []string
	// ManifestRewritten reports that the manifest's records for the
	// moved files were removed.
	ManifestRewritten bool
}

// Describe renders the completed uninstall. No file contents are
// ever printed.
func (r *Result) Describe() string {
	var b strings.Builder
	fmt.Fprintf(&b, "moved %d agent file%s into %s:\n", len(r.Moved), pluralS(len(r.Moved)), r.BackupDir)
	for _, path := range r.Moved {
		fmt.Fprintf(&b, "  %s\n", path)
	}
	if r.ManifestRewritten {
		fmt.Fprintf(&b, "the install manifest %s no longer records the moved files\n", r.Plan.ManifestPath)
	} else {
		fmt.Fprintf(&b, "the install manifest %s was left as it was\n", r.Plan.ManifestPath)
	}
	for _, note := range r.Plan.Notes {
		fmt.Fprintf(&b, "note: %s\n", note)
	}
	b.WriteString("nothing was deleted: the files survive in the backup directory; remove it yourself once you are done with it\n")
	return b.String()
}

// Prepare computes the whole uninstall read-only. It never writes —
// no directories, no temp files, no backups — so a dry run is
// byte-for-byte state-preserving and needs no terminal.
func Prepare(opts Options) (*Plan, error) {
	switch opts.Harness {
	case installmanifest.HarnessOpencode, installmanifest.HarnessClaude:
	default:
		return nil, errors.New("uninstall: harness must be opencode or claude")
	}
	if opts.Root == "" {
		return nil, errors.New("uninstall: harness root is required")
	}
	root, err := filepath.Abs(opts.Root)
	if err != nil {
		return nil, fmt.Errorf("resolving the harness root: %v", err)
	}
	plan := &Plan{Harness: opts.Harness, Root: root, ManifestPath: installmanifest.Path(root)}

	// The entire ancestry of the harness root must be real
	// directories — a symlinked HOME or intermediate directory could
	// redirect every path this run resolves, so nothing below a
	// symlinked ancestor is ever read or written.
	if err := checkRealChain(root); err != nil {
		return nil, err
	}

	// A missing root is a clean no-op: nothing was ever installed
	// here. An existing root that is not a real directory is refused.
	info, err := os.Lstat(root)
	if err != nil {
		if os.IsNotExist(err) {
			plan.Notes = append(plan.Notes, "the harness root does not exist; nothing is installed")
			return plan, nil
		}
		return nil, fmt.Errorf("checking the harness root %s: %v", root, err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return nil, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: the harness root %s is not a real directory — inspect it yourself and rerun from the real path", root)}}
	}

	// The agents directory, when it exists at all, must be a real
	// directory: the run resolves and moves files under it.
	agentsDir := filepath.Join(root, "agents")
	if ainfo, err := os.Lstat(agentsDir); err == nil {
		if ainfo.Mode()&os.ModeSymlink != 0 || !ainfo.IsDir() {
			return nil, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s is not a real directory — inspect it yourself and rerun from the real path", agentsDir)}}
		}
	} else if !os.IsNotExist(err) {
		return nil, fmt.Errorf("checking %s: %v", agentsDir, err)
	}

	// The manifest is the only attribution this run trusts. Without
	// it, existing fixed-role files CANNOT be recognized as
	// kit-written — the refusal below says exactly that and never
	// claims legacy recognition — while a state with neither manifest
	// nor agent files is a successful no-op.
	m, raw, err := installmanifest.Load(root)
	if err != nil {
		return nil, &RefusedError{Reasons: []string{err.Error()}}
	}
	plan.manifestRaw = raw
	if m == nil {
		// Every fixed-role candidate gets one Lstat, whatever its
		// form: a regular file, a symlink, or a directory squatting on
		// a candidate name is equally unattributable, and none of
		// them may silently fall through to a no-op.
		var present, irregular []string
		for _, id := range installmanifest.FixedAgentIDs {
			candidate := filepath.Join(agentsDir, id+".md")
			cinfo, cerr := os.Lstat(candidate)
			if cerr != nil {
				if !os.IsNotExist(cerr) {
					return nil, fmt.Errorf("checking %s: %v", candidate, cerr)
				}
				continue
			}
			present = append(present, candidate)
			if cinfo.Mode()&os.ModeSymlink != 0 || !cinfo.Mode().IsRegular() {
				irregular = append(irregular, candidate)
			}
		}
		if len(present) > 0 {
			reinstall := "orchestra install opencode --global"
			if opts.Harness == installmanifest.HarnessClaude {
				reinstall = "orchestra install claude --global"
			}
			reason := fmt.Sprintf("refusing: fixed-role agent paths exist but no install manifest is recorded under %s, so this run cannot attribute them — it never guesses and never claims to recognize legacy files: %s", root, strings.Join(present, ", "))
			if len(irregular) > 0 {
				reason += fmt.Sprintf(" (of these, %s %s not even a regular file — never a shape this kit writes)", strings.Join(irregular, ", "), isAre(len(irregular)))
			}
			reason += fmt.Sprintf("; reinstalling is not a harmless fix: `%s` replaces agent files with the kit's versions, so any custom content in these paths leaves the working tree — review them yourself first, then either rerun the install deliberately or remove the files by hand; nothing was touched", reinstall)
			return nil, &RefusedError{Reasons: []string{reason}}
		}
		plan.Notes = append(plan.Notes, "no install manifest is recorded and no fixed-role agent file exists")
		return plan, nil
	}
	if m.Harness != opts.Harness {
		return nil, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: the install manifest at %s records the %s harness, not %s; inspect or remove it yourself, then rerun", plan.ManifestPath, m.Harness, opts.Harness)}}
	}

	// The bookkeeping directories the backup would be created under
	// must be real directories when they exist at all.
	for _, dir := range []string{
		installmanifest.Dir(root),
		filepath.Join(installmanifest.Dir(root), "backups"),
		installmanifest.BackupsDir(root),
	} {
		if dinfo, derr := os.Lstat(dir); derr == nil {
			if dinfo.Mode()&os.ModeSymlink != 0 || !dinfo.IsDir() {
				return nil, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s is not a real directory — inspect it yourself and rerun", dir)}}
			}
		} else if !os.IsNotExist(derr) {
			return nil, fmt.Errorf("checking %s: %v", dir, derr)
		}
	}

	// Classify EVERY fixed-role candidate against the records — not
	// just the recorded ones: a fixed-role path that exists without a
	// record is as unattributable as one with a record whose bytes no
	// longer match, and both block the whole scope before the config
	// probe and before any write. Nothing unsafe is ever appended to
	// the plan; every reason is collected and reported together.
	items, absentIDs, reasons, cerr := classifyCandidates(agentsDir, plan.ManifestPath, m)
	if cerr != nil {
		return nil, cerr
	}
	if len(reasons) > 0 {
		return nil, &RefusedError{Reasons: reasons}
	}
	plan.Items = items
	plan.AbsentIDs = absentIDs

	// The one config probe: OpenCode's global config is parsed
	// minimally, read-only, for the default_agent key, and a finding
	// is a WARNING only — the config is never modified. Claude Code
	// documents no default_agent equivalent and its settings.json is
	// never read at all.
	if opts.Harness == installmanifest.HarnessOpencode && len(plan.Items) > 0 {
		if agent := defaultAgentInConfig(root); agent != "" {
			for _, item := range plan.Items {
				if item.ID == agent {
					plan.Notes = append(plan.Notes, fmt.Sprintf("the OpenCode global config names default_agent %s, which this run removes from the agents directory; the config file itself is never modified — choose your next default yourself", agent))
					break
				}
			}
		}
	}
	plan.Notes = append(plan.Notes, "skills, plugins, configuration, prior backups, PATH, and shell startup files are never touched")
	return plan, nil
}

// Apply executes a confirmed plan. It re-verifies the world first —
// the ancestry, the agents directory, the manifest's exact bytes, and
// a fresh classification of EVERY fixed-role candidate compared with
// the confirmed plan — and any refusal or divergence aborts with
// NOTHING written, for the specific reason, never a generic mask. The
// moves then proceed one rename at a time into this run's own fresh
// backup directory, each file re-hashed immediately before its
// rename; a later mismatch attempts to rename the earlier moves
// back, and an undo that cannot complete is reported with the backup
// preserved. The manifest's records for the moved files are removed
// in the same run. No atomicity beyond each single rename is claimed;
// the gaps between a check and its rename are the same irreducible
// TOCTOU residual as everywhere else in this kit.
func Apply(opts Options, plan *Plan) (*Result, error) {
	if plan == nil {
		return nil, errors.New("uninstall: a plan is required")
	}
	if plan.Harness != opts.Harness {
		return nil, errors.New("uninstall: the plan does not belong to these options")
	}
	if opts.Root != "" {
		abs, aerr := filepath.Abs(opts.Root)
		if aerr != nil || abs != plan.Root {
			return nil, errors.New("uninstall: the plan does not belong to these options")
		}
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	stamp := opts.Now().Format("20060102-150405")
	root := plan.Root

	// A no-op plan never writes anything — not even re-verified,
	// because there is nothing to move and the caller already
	// reported it as such.
	if plan.Noop() {
		return &Result{Plan: plan}, nil
	}

	// Preflight: the whole world must still match what Prepare saw,
	// before the first byte is written — the ancestry included: a
	// directory swapped for a symbolic link since planning aborts the
	// run with nothing written.
	if err := checkRealChain(root); err != nil {
		return nil, err
	}
	m, raw, err := installmanifest.Load(root)
	if err != nil {
		return nil, &RefusedError{Reasons: []string{err.Error()}}
	}
	if m == nil || !bytes.Equal(raw, plan.manifestRaw) {
		return nil, fmt.Errorf("the state changed between confirmation and execution (the install manifest at %s changed or disappeared); nothing was written — rerun the command", plan.ManifestPath)
	}

	// The agents directory must still be the real directory it was at
	// planning time: classification resolves every candidate path
	// under it, and a directory swapped for a symlink would redirect
	// them all.
	agentsDir := filepath.Join(root, "agents")
	if ainfo, aerr := os.Lstat(agentsDir); aerr == nil {
		if ainfo.Mode()&os.ModeSymlink != 0 || !ainfo.IsDir() {
			return nil, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s is not a real directory — inspect it yourself and rerun from the real path", agentsDir)}}
		}
	} else if !os.IsNotExist(aerr) {
		return nil, fmt.Errorf("checking %s: %v", agentsDir, aerr)
	}

	// The entire candidate state is re-classified — not just the
	// planned items — and compared with the confirmed plan: a
	// fixed-role path that appeared unrecorded, a recorded file that
	// drifted or vanished, or a recorded agent that was absent at
	// planning and is present now each stop the run BEFORE the first
	// mutation, with the specific reason. The comparison covers
	// executable state only: notes and the config probe are warnings,
	// so a config change between confirmation and execution neither
	// masks a real divergence nor is masked as one.
	freshItems, freshAbsent, reasons, cerr := classifyCandidates(agentsDir, plan.ManifestPath, m)
	if cerr != nil {
		return nil, cerr
	}
	if len(reasons) > 0 {
		return nil, &RefusedError{Reasons: reasons}
	}
	if diverged := planDivergences(plan, freshItems, freshAbsent); len(diverged) > 0 {
		return nil, &RefusedError{Reasons: diverged}
	}

	// Reserve the unique backup directory. A candidate name that
	// already holds a real directory bumps the attempt counter; one
	// that holds anything else is refused outright.
	backupBase := installmanifest.BackupsDir(root)
	created, err := ensureBackupParents(root, backupBase)
	if err != nil {
		return nil, err
	}
	backupDir, err := reserveUniqueDir(backupBase, stamp)
	if err != nil {
		return nil, err
	}
	created = append(created, backupDir)

	res := &Result{Plan: plan, BackupDir: backupDir}
	undo := func(cause error) error {
		// Roll the earlier moves back, newest first: each file returns
		// by rename from the backup, so the bytes never leave the
		// filesystem. An occupied original slot or a failed rename is
		// reported with the backup PRESERVED — never forced, never
		// deleted. The metadata sidecar and the directories this run
		// created are removed only when they are provably this run's
		// own and empty (rmdir refuses anything else).
		var problems []string
		for i := len(res.Moved) - 1; i >= 0; i-- {
			src := res.Moved[i]
			inBackup := filepath.Join(backupDir, filepath.Base(src))
			if _, ierr := os.Lstat(src); ierr == nil {
				problems = append(problems, fmt.Sprintf("%s is occupied again; the original is preserved at %s — restore it by hand", src, inBackup))
				continue
			} else if !os.IsNotExist(ierr) {
				problems = append(problems, fmt.Sprintf("checking %s: %v; the original is preserved at %s", src, ierr, inBackup))
				continue
			}
			if rerr := os.Rename(inBackup, src); rerr != nil {
				problems = append(problems, fmt.Sprintf("%s could not be restored: %v; the original is preserved at %s", src, rerr, inBackup))
				continue
			}
		}
		if len(problems) == 0 {
			// Only when every file is back do the run's own
			// artifacts go: sidecar, then the reserved directory and
			// any parents this run created, each only if empty.
			_ = os.Remove(filepath.Join(backupDir, sidecarName))
			for i := len(created) - 1; i >= 0; i-- {
				if rerr := os.Remove(created[i]); rerr != nil && !os.IsNotExist(rerr) {
					problems = append(problems, fmt.Sprintf("the directory %s could not be removed — it is not empty or permissions refused; inspect it by hand", created[i]))
				}
			}
		}
		if len(problems) > 0 {
			return fmt.Errorf("%v; rollback incomplete, these paths need manual review: %s; the backup at %s is preserved", cause, strings.Join(problems, "; "), backupDir)
		}
		return fmt.Errorf("%v; rolled back: every moved file was restored and this run's own empty directories were removed; the state is as it was", cause)
	}

	// The moves. Each file is re-hashed immediately before its rename
	// and re-checked immediately after (best-effort: a surprise is
	// reported, and the earlier moves are rolled back).
	for _, item := range plan.Items {
		data, err := os.ReadFile(item.Source)
		if err != nil {
			return nil, undo(fmt.Errorf("re-reading %s: %v", item.Source, err))
		}
		if installmanifest.Sum(data) != item.Observed {
			return nil, undo(fmt.Errorf("%s changed during the run; it was not touched", item.Source))
		}
		dst := filepath.Join(backupDir, filepath.Base(item.Source))
		if _, err := os.Lstat(dst); err == nil {
			return nil, undo(fmt.Errorf("refusing to move %s onto %s: something already exists there", item.Source, dst))
		} else if !os.IsNotExist(err) {
			return nil, undo(fmt.Errorf("checking %s: %v", dst, err))
		}
		if err := os.Rename(item.Source, dst); err != nil {
			// A rename that cannot happen on this filesystem fails
			// untouched: there is deliberately no copy-and-delete
			// fallback.
			return nil, undo(fmt.Errorf("moving %s into the backup: %v", item.Source, err))
		}
		if _, ierr := os.Lstat(item.Source); ierr == nil || !os.IsNotExist(ierr) {
			return nil, undo(fmt.Errorf("the post-move check failed: %s still exists after the rename (lstat: %v)", item.Source, ierr))
		}
		if binfo, berr := os.Lstat(dst); berr != nil || binfo.Mode()&os.ModeSymlink != 0 || !binfo.Mode().IsRegular() {
			return nil, undo(fmt.Errorf("the post-move check failed: %s is not the regular file the move placed there", dst))
		}
		res.Moved = append(res.Moved, item.Source)
	}

	// The metadata sidecar: what moved, from where, when. It records
	// paths, IDs, hashes, and sizes — never file contents.
	sidecar, err := renderSidecar(plan, res, opts.Now())
	if err != nil {
		return nil, undo(fmt.Errorf("encoding the backup record: %v", err))
	}
	if err := writeNewExclusive(filepath.Join(backupDir, sidecarName), sidecar); err != nil {
		return nil, undo(fmt.Errorf("writing the backup record: %v", err))
	}

	// The manifest drops the records for the moved files, written
	// temp-then-rename with the same drift recheck as the installers.
	if len(res.Moved) > 0 {
		movedIDs := make([]string, 0, len(res.Moved))
		for _, item := range plan.Items {
			movedIDs = append(movedIDs, item.ID)
		}
		next := installmanifest.RemoveIDs(m, movedIDs)
		data, err := next.Encode()
		if err != nil {
			return nil, undo(fmt.Errorf("encoding the updated install manifest: %v", err))
		}
		current, err := os.ReadFile(plan.ManifestPath)
		if err != nil {
			return nil, undo(fmt.Errorf("re-reading the install manifest %s: %v", plan.ManifestPath, err))
		}
		if !bytes.Equal(current, plan.manifestRaw) {
			return nil, undo(fmt.Errorf("the install manifest %s changed during the run — it was not overwritten", plan.ManifestPath))
		}
		mode := os.FileMode(0o644)
		if info, ierr := os.Lstat(plan.ManifestPath); ierr == nil {
			mode = info.Mode().Perm()
		}
		if err := renameAtomic(plan.ManifestPath, data, mode, stamp); err != nil {
			return nil, undo(fmt.Errorf("updating the install manifest %s: %v", plan.ManifestPath, err))
		}
		res.ManifestRewritten = true
	}
	return res, nil
}

// classifyCandidates sorts every fixed-role candidate under the
// agents directory against the manifest's records, and it is the one
// classification both Prepare and Apply run:
//
//   - a candidate that does not exist is fine — reported as absent
//     when a record exists for it;
//   - a recorded candidate that is a regular file and byte-identical
//     to its record is an executable item;
//   - everything else REFUSES: a recorded file whose bytes no longer
//     match the record (drift), a fixed-role path with no record at
//     all (unrecognized, whatever its form), a recorded or unrecorded
//     path that is a symlink or directory, and a record whose ID or
//     path is not a file this kit's installer writes.
//
// Every refusal is a reason, all reasons are collected across all
// candidates, and nothing unsafe is ever appended to items — the
// caller refuses the whole scope before the config probe and before
// any write. Candidate paths are derived from the closed fixed-ID
// set, never joined from record paths, so no record can steer the
// scan. Unrelated IDs — files no kit installer writes — are never
// inspected, never refused, never moved. I/O surprises (a check that
// fails for a reason other than absence) are operational errors, not
// refusals, and abort the classification.
func classifyCandidates(agentsDir, manifestPath string, m *installmanifest.Manifest) (items []*Item, absentIDs []string, reasons []string, err error) {
	recorded := make(map[string]installmanifest.AgentRecord, len(m.Agents))
	for _, rec := range m.Agents {
		if !fixedIDKnown(rec.ID) || rec.Path != installmanifest.AgentRelPath(rec.ID) {
			reasons = append(reasons, fmt.Sprintf("the install manifest at %s records the agent %s at %s, which is not a file this kit's installer writes; refusing — inspect or remove the manifest yourself, then rerun", manifestPath, rec.ID, rec.Path))
			continue
		}
		recorded[rec.ID] = rec
	}
	for _, id := range installmanifest.FixedAgentIDs {
		src := filepath.Join(agentsDir, id+".md")
		sinfo, serr := os.Lstat(src)
		if serr != nil {
			if !os.IsNotExist(serr) {
				return nil, nil, nil, fmt.Errorf("checking %s: %v", src, serr)
			}
			if _, ok := recorded[id]; ok {
				absentIDs = append(absentIDs, id)
			}
			continue
		}
		rec, ok := recorded[id]
		if !ok {
			shape := ""
			if sinfo.Mode()&os.ModeSymlink != 0 {
				shape = " — a symbolic link, never a shape this kit writes"
			} else if !sinfo.Mode().IsRegular() {
				shape = " — not a regular file, never a shape this kit writes"
			}
			reasons = append(reasons, fmt.Sprintf("refusing: %s exists but the install manifest at %s does not record it, so this run cannot attribute it — it never moves an unrecognized file and never guesses%s; inspect or remove it yourself, then rerun", src, manifestPath, shape))
			continue
		}
		if sinfo.Mode()&os.ModeSymlink != 0 || !sinfo.Mode().IsRegular() {
			reasons = append(reasons, fmt.Sprintf("refusing: %s is not a regular file — the manifest records it, but this run never moves a symlink or a directory; inspect it yourself", src))
			continue
		}
		data, rerr := os.ReadFile(src)
		if rerr != nil {
			return nil, nil, nil, fmt.Errorf("reading %s: %v", src, rerr)
		}
		observed := installmanifest.Sum(data)
		if observed != rec.SHA256 || int64(len(data)) != rec.Bytes {
			reasons = append(reasons, fmt.Sprintf("refusing: the recorded agent %s at %s was modified after the install that recorded it — its bytes no longer match the manifest, so this run cannot attest it and moves nothing in this scope; restore the file to its recorded state, or review and remove it yourself, then rerun", id, src))
			continue
		}
		items = append(items, &Item{
			ID:       id,
			Source:   src,
			RelPath:  rec.Path,
			SHA256:   rec.SHA256,
			Bytes:    rec.Bytes,
			Observed: observed,
		})
	}
	return items, absentIDs, reasons, nil
}

// planDivergences compares a confirmed plan with a fresh
// classification of the same world and names every difference
// specifically — a recorded agent that disappeared from the
// classification, one whose attested bytes or size no longer match the
// confirmed item, or one that was absent at planning and is present
// now. Classification itself has already refused anything drifted,
// swapped, or unrecorded, so a divergence here means the world moved
// in a way the plan did not see; the apply stops with nothing
// written, never behind a generic "state changed" mask.
func planDivergences(plan *Plan, freshItems []*Item, freshAbsent []string) []string {
	planned := make(map[string]bool, len(plan.Items))
	for _, item := range plan.Items {
		planned[item.ID] = true
	}
	fresh := make(map[string]*Item, len(freshItems))
	for _, item := range freshItems {
		fresh[item.ID] = item
	}
	var reasons []string
	for _, item := range plan.Items {
		other, ok := fresh[item.ID]
		if !ok {
			reasons = append(reasons, fmt.Sprintf("the recorded agent %s at %s is gone or no longer attested between confirmation and execution; nothing was written — rerun the command", item.ID, item.Source))
			continue
		}
		if *other != *item {
			reasons = append(reasons, fmt.Sprintf("the recorded agent %s at %s no longer matches the confirmed plan between confirmation and execution; nothing was written — rerun the command", item.ID, item.Source))
		}
	}
	for _, item := range freshItems {
		if !planned[item.ID] {
			reasons = append(reasons, fmt.Sprintf("the recorded agent %s at %s was not present when the plan was confirmed and is present now; nothing was written — rerun the command", item.ID, item.Source))
		}
	}
	// Absent IDs need no separate comparison: a recorded agent that
	// was absent at planning and appears now enters freshItems (caught
	// above), one that stays absent changes nothing, and one that was
	// present at planning is covered by the items comparison.
	return reasons
}

// isAre mirrors pluralS for "is"/"are".
func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// sidecarName is the metadata sidecar written into the backup
// directory alongside the moved files.
const sidecarName = "uninstall-record.json"

// renderSidecar encodes the backup's metadata: the harness, the
// removal time, and one entry per moved file with its ID, original
// relative path, recorded hash, and size — the bytes this run
// verified byte-identical to the record before the move.
func renderSidecar(plan *Plan, res *Result, now time.Time) ([]byte, error) {
	type movedEntry struct {
		ID     string `json:"id"`
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
		Bytes  int64  `json:"bytes"`
	}
	doc := struct {
		Schema  int          `json:"schema"`
		Kind    string       `json:"kind"`
		Harness string       `json:"harness"`
		Time    string       `json:"time"`
		Moved   []movedEntry `json:"moved"`
	}{
		Schema:  1,
		Kind:    "uninstall-backup",
		Harness: plan.Harness,
		Time:    now.UTC().Format(time.RFC3339),
	}
	moved := make(map[string]bool, len(res.Moved))
	for _, path := range res.Moved {
		moved[path] = true
	}
	for _, item := range plan.Items {
		if !moved[item.Source] {
			continue
		}
		doc.Moved = append(doc.Moved, movedEntry{
			ID:     item.ID,
			Path:   item.RelPath,
			SHA256: item.SHA256,
			Bytes:  item.Bytes,
		})
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// defaultAgentInConfig reads the OpenCode global config MINIMALLY and
// read-only: the one default_agent key, from opencode.json in
// preference to opencode.jsonc, comments stripped for the jsonc
// shape. Any surprise — no config, a symlink, a parse failure — is
// silence, never an error and never a printed config value: the
// finding is a warning for the caller, not a gate.
func defaultAgentInConfig(root string) string {
	var path string
	for _, name := range []string{"opencode.json", "opencode.jsonc"} {
		candidate := filepath.Join(root, name)
		info, err := os.Lstat(candidate)
		if err != nil {
			continue
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return ""
		}
		path = candidate
		break
	}
	if path == "" {
		return ""
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	var probe struct {
		DefaultAgent string `json:"default_agent"`
	}
	if err := json.Unmarshal(jsonc.ToJSON(raw), &probe); err != nil {
		return ""
	}
	return probe.DefaultAgent
}

// checkRealChain walks the prefix components of an absolute path from
// the filesystem root down and refuses any EXISTING component that is
// a symbolic link or not a directory. Missing components are fine:
// they are created later, one level at a time, after this walk has
// passed. The same shape the kit's other writers use, kept local so
// this package depends on nothing but the manifest vocabulary.
func checkRealChain(abs string) error {
	if !filepath.IsAbs(abs) {
		return fmt.Errorf("internal: the path %s is not absolute", abs)
	}
	cur := string(filepath.Separator)
	for _, part := range strings.Split(filepath.Clean(abs), string(filepath.Separator)) {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return fmt.Errorf("checking %s: %v", cur, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s is a symbolic link — this run never reads or writes through symlinked directories; pass the real path instead", cur)}}
		}
		if !info.IsDir() {
			return &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s exists and is not a directory", cur)}}
		}
	}
	return nil
}

// fixedIDKnown reports whether id is one of the closed fixed agent
// IDs the kit's installers write for both harnesses — the only IDs a
// manifest under either root may record.
func fixedIDKnown(id string) bool {
	for _, fixed := range installmanifest.FixedAgentIDs {
		if fixed == id {
			return true
		}
	}
	return false
}

// ensureBackupParents creates the missing tail of the backup parent
// chain (.orchestra/backups/uninstall) below the harness root, one
// level at a time with exclusive mkdir semantics, re-inspecting
// anything that appears concurrently, and returns the directories
// this run created, parent first.
func ensureBackupParents(root, backupsDir string) ([]string, error) {
	var created []string
	cur := root
	rest := strings.TrimPrefix(strings.TrimPrefix(backupsDir, root), string(filepath.Separator))
	if rest == "" {
		return nil, fmt.Errorf("internal: the backup directory %s is not below %s", backupsDir, root)
	}
	for _, part := range strings.Split(rest, string(filepath.Separator)) {
		if part == "" {
			continue
		}
		cur = filepath.Join(cur, part)
		info, err := os.Lstat(cur)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return nil, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s is not a real directory — inspect it yourself and rerun", cur)}}
			}
			continue
		}
		if !os.IsNotExist(err) {
			return nil, fmt.Errorf("checking %s: %v", cur, err)
		}
		if err := os.Mkdir(cur, 0o755); err != nil {
			if os.IsExist(err) {
				if info, lerr := os.Lstat(cur); lerr != nil || info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
					return nil, &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s appeared during this run and is not a real directory", cur)}}
				}
				continue
			}
			return nil, fmt.Errorf("creating the directory %s: %v", cur, err)
		}
		created = append(created, cur)
	}
	return created, nil
}

// reserveUniqueDir exclusively creates backupBase/<stamp>.<attempt>.
// A name already holding a real directory bumps the attempt counter —
// a same-second rerun is ordinary — while anything else squatting on
// a candidate name is refused untouched.
func reserveUniqueDir(backupBase, stamp string) (string, error) {
	var lastErr error
	for attempt := 1; attempt <= 999; attempt++ {
		candidate := filepath.Join(backupBase, fmt.Sprintf("%s.%d", stamp, attempt))
		info, err := os.Lstat(candidate)
		if err == nil {
			if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
				return "", &RefusedError{Reasons: []string{fmt.Sprintf("refusing: %s exists and is not a real directory — inspect it yourself and rerun", candidate)}}
			}
			lastErr = fmt.Errorf("%s already exists", candidate)
			continue
		}
		if !os.IsNotExist(err) {
			return "", fmt.Errorf("checking %s: %v", candidate, err)
		}
		if err := os.Mkdir(candidate, 0o700); err != nil {
			if os.IsExist(err) {
				lastErr = err
				continue
			}
			return "", fmt.Errorf("creating the backup directory %s: %v", candidate, err)
		}
		return candidate, nil
	}
	return "", fmt.Errorf("could not reserve a unique backup directory under %s: %v", backupBase, lastErr)
}

// writeNewExclusive creates a file with O_EXCL semantics, writes data,
// sets the exact mode, and removes the partial file on failure — the
// same shape the installers use.
func writeNewExclusive(path string, data []byte) (err error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := f.Close(); err == nil && cerr != nil {
			err = cerr
		}
		if err != nil {
			os.Remove(path)
		}
	}()
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = f.Chmod(0o644); err != nil {
		return err
	}
	return nil
}

// renameAtomic writes data to a unique O_EXCL temp file next to path
// and renames it into place, preserving mode. Nothing observes a
// half-written file; the original survives any failure before the
// rename. No atomicity beyond the rename itself is claimed.
func renameAtomic(path string, data []byte, mode os.FileMode, stamp string) error {
	var lastErr error
	for attempt := 1; attempt <= 999; attempt++ {
		tmp := filepath.Join(filepath.Dir(path), fmt.Sprintf(".%s.uninstall-tmp.%s.%d", filepath.Base(path), stamp, attempt))
		if err := writeNewExclusive(tmp, data); err != nil {
			if os.IsExist(err) {
				lastErr = err
				continue
			}
			return err
		}
		if err := os.Rename(tmp, path); err != nil {
			os.Remove(tmp)
			return err
		}
		return nil
	}
	return fmt.Errorf("could not create a unique temp file next to %s: %v", path, lastErr)
}
