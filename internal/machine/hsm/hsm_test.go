package hsm

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// block is what mmlsattr -L writes of one file, as in IBM's guide to Storage Archive 1.3.2.2.
// label is the name of the last line: Windows attributes there, Misc attributes in versions
// of Storage Scale before 5.1.
func block(name, label, attributes string) string {
	return "file name:            " + name + `
metadata replication: 1 max 2
data replication:     1 max 2
immutable:            no
appendOnly:           no
flags:
storage pool name:    system
fileset name:         root
snapshot name:
creation time:        Mon Aug 31 15:40:54 2015
` + label + attributes + "\n"
}

// TestTheStatesAreReadFromMmlsattr reads blocks of both versions, with each word that tells a
// state, and one that has no such line.
func TestTheStatesAreReadFromMmlsattr(t *testing.T) {
	out := block("/g/resident", "Windows attributes:   ", "ARCHIVE") +
		block("/g/premigrated", "Windows attributes:   ", "ARCHIVE PREMIGRATED") +
		block("/g/offline", "Windows attributes:   ", "ARCHIVE OFFLINE") +
		block("/g/old: name", "Misc attributes:      ", "ARCHIVE MIGRATED") +
		block("/g/readonly", "Misc attributes:      ", "ARCHIVE READONLY") +
		block("/g/ends in a space ", "Windows attributes:   ", "PREMIGRATED") +
		"file name:            /g/none\nimmutable:            no\n" +
		block("/g/encrypted", "Windows attributes:   ", "ARCHIVE OFFLINE") + `Encrypted:            yes
gpfs.Encryption:
0x454147430001008C525B9D470000000000010001000200200008000254E60BA4024AC1D500010001
EncPar 'AES:256:XTS:FEK:HMACSHA512'
   type: wrapped FEK WrpPar 'AES:KWRAP' CmbPar 'XORHMACSHA512'
`
	want := map[string]State{
		"/g/resident": Resident, "/g/premigrated": Premigrated, "/g/offline": Migrated,
		"/g/old: name": Migrated, "/g/readonly": Resident, "/g/encrypted": Migrated,
		"/g/ends in a space ": Premigrated,
	}
	got := parse(strings.NewReader(out))
	if len(got) != len(want) {
		t.Errorf("%v", got)
	}
	for name, s := range want {
		if got[name] != s {
			t.Errorf("%s: %d, want %d", name, got[name], s)
		}
	}
}

// TestRunningTasksAreCounted reads eeadm task list as IBM's guide to Storage Archive shows it.
func TestRunningTasksAreCounted(t *testing.T) {
	out := `TaskID Type               Priority Status #DRV           CreatedTime(-0700) StartedTime(-0700)
  7168 selective_recall H           running 0            2019-01-10_16:27:30 2019-01-10_16:27:30
  7169 selective_recall H           waiting 0            2019-01-10_16:27:30 2019-01-10_16:27:30
  7170 migrate M           running        1      2019-01-08_16:11:28       2019-01-08_16:11:28
  7171 migrate M           interrupted        0      2019-01-08_16:11:28       2019-01-08_16:11:28
  7172 migrate M           running        1      2019-01-08_16:11:28       2019-01-08_16:11:28
  7173 migrate M           running        1      2019-01-08_16:11:28       2019-01-08_16:11:28
`
	got := parseTasks([]byte(out))
	if got.Running != 4 || strings.Join(got.IDs, ",") != "7168,7170,7172" {
		t.Errorf("%+v", got)
	}
	// The heads alone, and nothing at all.
	for _, out := range []string{"TaskID Type Priority Status #DRV CreatedTime(-0700) StartedTime(-0700)\n", ""} {
		if got := parseTasks([]byte(out)); got.Running != 0 {
			t.Errorf("%q: %+v", out, got)
		}
	}
}

// TestThePunchScriptTakesThePremigratedFiles writes a script and looks at its rules.
func TestThePunchScriptTakesThePremigratedFiles(t *testing.T) {
	var b bytes.Buffer
	p := Punch{Top: "/gpfs/it's here", Pool: "pool1@lib1,pool2@lib2", Days: 90, At: time.Date(2026, 12, 17, 9, 0, 0, 0, time.UTC), By: "duxt 0.4.0"}
	if err := p.Write(&b); err != nil {
		t.Fatal(err)
	}
	script := b.String()
	for _, want := range []string{
		"#!/bin/bash\n",
		"# Written by duxt 0.4.0 on 2026-12-17T09:00:00Z.\n",
		"RULE EXTERNAL POOL 'tape' EXEC '/opt/ibm/ltfsee/bin/eeadm' OPTS '-p pool1@lib1,pool2@lib2'\n",
		"RULE 'stub' MIGRATE TO POOL 'tape' WHERE MISC_ATTRIBUTES LIKE '%M%' AND MISC_ATTRIBUTES NOT LIKE '%V%' AND (CURRENT_TIMESTAMP - ACCESS_TIME) > INTERVAL '90' DAYS AND (CURRENT_TIMESTAMP - MODIFICATION_TIME) > INTERVAL '90' DAYS\n",
		"PATH_NAME LIKE '%/.SpaceMan/%'",
		`/usr/lpp/mmfs/bin/mmapplypolicy '/gpfs/it'\''s here' -P "$policy" -L 1` + "\n",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("no %q in\n%s", want, script)
		}
	}
	// Without days, all premigrated files.
	b.Reset()
	p.Days = 0
	p.Top = "/a\nb"
	p.Write(&b)
	if strings.Contains(b.String(), "ACCESS_TIME") || !strings.Contains(b.String(), `below /a\nb`+"\n") {
		t.Error(b.String())
	}
}

// TestPoolNames takes the names that a policy can have, and no others.
func TestPoolNames(t *testing.T) {
	for s, want := range map[string]bool{
		"pool1@lib1": true, "pool1@lib1,pool2@lib2": true, "pool_1.a-b": true,
		"": false, "pool1@": false, "@lib": false, "pool1,": false, "a'b": false, "a b": false, "a\nb": false,
	} {
		if PoolName(s) != want {
			t.Errorf("%q: %v", s, !want)
		}
	}
}
