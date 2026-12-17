package hsm

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// Punch is a script that gives back the space on the disk of the premigrated files below a
// folder: Storage Archive keeps them on tape already, and leaves stubs. It is run by root on
// a node where Storage Archive is installed, which is rarely the one that measured them.
type Punch struct {
	// Top is the folder, as a whole path.
	Top string
	// Pool is the tape pool and library, as pool@library, or several of them with commas
	// in between. The files are on them already.
	Pool string
	// Days leaves out the files read or written fewer days ago, to the second, as a scan with
	// --older-than does. 0 takes all.
	Days int
	// At is when it was written, and By the program that wrote it.
	At time.Time
	By string
}

// Write writes the script. The rules are those of IBM's guide to the policies of Storage
// Scale: a file is premigrated when its attributes have M and not V. The folders that Storage
// Scale and Storage Archive keep for themselves are left out.
func (p Punch) Write(w io.Writer) error {
	where := "MISC_ATTRIBUTES LIKE '%M%' AND MISC_ATTRIBUTES NOT LIKE '%V%'"
	if p.Days > 0 {
		// The time between, and not the days of the calendar: one read yesterday evening is
		// not a day old this morning.
		where += fmt.Sprintf(" AND (CURRENT_TIMESTAMP - ACCESS_TIME) > INTERVAL '%d' DAYS", p.Days)
		where += fmt.Sprintf(" AND (CURRENT_TIMESTAMP - MODIFICATION_TIME) > INTERVAL '%d' DAYS", p.Days)
	}
	lines := []string{
		"#!/bin/bash",
		fmt.Sprintf("# Written by %s on %s.", p.By, p.At.Format(time.RFC3339)),
		"# Gives back the space on the disk of the files below " + comment(p.Top),
		"# that IBM Storage Archive keeps on tape already: it leaves stubs, and reading such a file",
		"# waits for its tape. Run it as root on a node where Storage Archive is installed.",
		"set -euo pipefail",
		"",
		"policy=$(mktemp)",
		`trap 'rm -f "$policy"' EXIT`,
		`cat > "$policy" <<'POLICY'`,
		"RULE 'exclude' EXCLUDE WHERE (PATH_NAME LIKE '%/.SpaceMan/%' OR PATH_NAME LIKE '%/.snapshots/%' OR",
		"  PATH_NAME LIKE '%/.ltfsee/%' OR PATH_NAME LIKE '%/.mmSharedTmpDir/%' OR FILE_NAME LIKE '%.mmbackupShadow%')",
		fmt.Sprintf("RULE EXTERNAL POOL 'tape' EXEC '%s' OPTS '-p %s'", eeadmAt, p.Pool),
		"RULE 'stub' MIGRATE TO POOL 'tape' WHERE " + where,
		"POLICY",
		"",
		"echo '== eeadm task list'",
		eeadmAt + " task list || true",
		"echo '== mmapplypolicy'",
		fmt.Sprintf(`/usr/lpp/mmfs/bin/mmapplypolicy %s -P "$policy" -L 1`, quoted(p.Top)),
	}
	_, err := io.WriteString(w, strings.Join(lines, "\n")+"\n")
	return err
}

// PoolName reports whether a text can be the tape pools of a punch script: pool@library, or
// several of them with commas in between, in letters, digits and _ . -.
func PoolName(s string) bool {
	for pool := range strings.SplitSeq(s, ",") {
		name, library, _ := strings.Cut(pool, "@")
		if !word(name) || strings.Contains(pool, "@") && !word(library) {
			return false
		}
	}
	return true
}

// word reports whether a name is made of letters, digits and _ . - only.
func word(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}

// quoted is a path for bash: in single quotes, with each single quote of it written apart.
func quoted(path string) string { return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'" }

// comment is a path in a comment, on one line.
func comment(path string) string { return strings.NewReplacer("\n", `\n`, "\r", `\r`).Replace(path) }
