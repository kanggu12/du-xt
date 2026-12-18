package i18n

import "maps"

// The texts of --help and the errors of a wrong command line, apart from what the
// commands write. A word in `backquotes` is the name of an option's value. The names are
// in Latin letters in both languages: the page lines them up by their number, and a
// Korean letter is two cells wide.
func init() {
	maps.Copy(en, helpEn)
	maps.Copy(ko, helpKo)
}

var helpEn = map[string]string{
	"help.usage":        "Usage:",
	"help.commands":     "Commands:",
	"help.options":      "Options:",
	"help.examples":     "Examples:",
	"help.more":         "\"duxt COMMAND --help\" has more about a command. A folder named like a command is ./NAME.",
	"help.flag":         "show this help",
	"help.help":         "Show the help of a command",
	"help.version":      "Print the version",
	"help.version-flag": "print the version",

	"help.root.short": "Show what fills a disk",
	"help.root.long": `Show what fills a disk.

In a terminal, duxt alone opens a screen on the folder it is in, and duxt with
a folder shows what is in it, the largest first. With any of du's output
options, or into a file or a program, it writes lines as du does.`,
	"help.root.example": `  duxt                    the screen, in the folder you are in
  duxt /data              what is in /data, the largest first
  duxt -x /               the root disk, without other disks mounted in it
  duxt -sh /data/*        as du -sh
  duxt --json /data       every folder, for a program
  duxt check --max=500G /data`,
	"help.all":         "show files as well as folders",
	"help.summarize":   "show only the folders given",
	"help.depth":       "show folders down to this `depth`; 0 is the same as -s",
	"help.total":       "add up the folders given; what they share counts once",
	"help.human":       "write sizes like 4.0K and 13G",
	"help.si":          "the same with powers of 1000",
	"help.kilobytes":   "write sizes in blocks of 1K, the default",
	"help.megabytes":   "write sizes in blocks of 1M",
	"help.bytes":       "the same as --apparent-size --block-size=1",
	"help.block":       "write sizes in blocks of this `size`, like 4096 or 1M",
	"help.apparent":    "show the length of the files, not the space on disk",
	"help.inodes":      "show the number of files and folders",
	"help.threshold":   "show only folders of at least this `size`, or at most with a - before it",
	"help.null":        "end lines with a zero byte",
	"help.json-each":   "write JSON, one object for each folder given",
	"help.json":        "write JSON",
	"help.csv":         "write CSV",
	"help.prom":        "write Prometheus metrics of the folders given, or down to -d",
	"help.one-fs":      "leave out other filesystems mounted inside",
	"help.exclude":     "leave out files and folders that match the `pattern`",
	"help.exclude-x":   "the same for every pattern in a `file`, one on each line",
	"help.dereference": "measure what a link given as a folder points at",
	"help.jobs":        "read `n` folders at once (default %d)",
	"help.time-limit":  "stop after this `time`, like 30s or 5m, and show what was measured",
	"help.errors":      "list everything that could not be read",
	"help.gentle":      "go easy on a shared filesystem: lowest priority, fewer readers (on by itself on GPFS)",
	"help.no-gentle":   "read at full speed on GPFS as well",
	"help.tape":        "show what is on tape only, or off GPFS the holes of sparse files (on by itself on GPFS)",
	"help.no-tape":     "leave out what is on tape only on GPFS as well",
	"help.older-than":  "count only the files not read or written since this `time`: 90d, 90 (days) or 2026-01-01",

	"help.now.short": "Show what fills a disk right now, without reading its folders",
	"help.now.long": `Show what fills a disk right now, without reading its folders.

duxt watches the disk that holds the folder for a while: how fast it fills, the
files that grew and the programs that wrote them, and the deleted files that
programs still hold open. It looks at the files every program holds open, every
second. With root it also follows each file made and written in between.`,
	"help.now.example": `  duxt now                  the disk of this folder, for 5 seconds
  duxt now --for 1m /var
  duxt now --json /data`,
	"help.now.for": "the `time` to watch, like 30s or 2m; Ctrl-C ends it early (default 5s)",

	"help.grew.short": "Show what was made or written lately, without an earlier scan",
	"help.grew.long": `Show what was made or written lately, without an earlier scan.

duxt reads when each file was made and last written. A file made in the period
counts in full. An older file written to in it grew by anything from nothing to
its whole size, and counts apart. What was deleted leaves nothing to count.`,
	"help.grew.example": `  duxt grew /data              what grew in the last day
  duxt grew --since 7d /data
  duxt grew --since 2026-12-01 --json /data`,
	"help.grew.since": "the `time` to count from: 90m, 36h, 7d, 2w, 1y, or a date like 2026-12-01 (default 1d)",
	"help.grew.depth": "with --json and --csv, show folders down to this `depth`",

	"help.save.short": "Save the size of every folder, to compare with later",
	"help.save.long": `Save the size of every folder, to compare with later.

duxt diff compares a saved scan with the folder as it is then, or with another
saved scan. Scans are kept in $XDG_STATE_HOME/duxt/saved, or in
~/.local/state/duxt/saved, unless -o names a file.`,
	"help.save.example": `  duxt save /data
  duxt save -x -o root.duxt /`,
	"help.save.output": "write it to this `file`",

	"help.diff.short": "Compare a saved scan with the folder now, or with another saved scan",
	"help.diff.long": `Compare a saved scan with the folder now, or with another saved scan.

duxt diff takes the newest scan of the folder that duxt save kept and that ran
to its end, or the newest from --since or before. It scans the folder now and
shows every folder that changed. A folder that was moved or renamed is told
apart where the filesystem records when folders were made. The scan now counts
as the saved one did: with its -x and --exclude, unless the command line gives
any of them.`,
	"help.diff.example": `  duxt diff /data                      since the last saved scan
  duxt diff --since 7d /data           since the scan saved a week ago, or before
  duxt diff --from root.duxt           the folder that scan is of, now
  duxt diff --from old.duxt --to new.duxt`,
	"help.diff.since": "take the newest saved scan from this `time` or before: 7d, 2w, or a date like 2026-12-01",
	"help.diff.from":  "compare from this saved `file`",
	"help.diff.to":    "compare to this saved `file`, not to the folder now",

	"help.by.short": "Show what each owner or group has in a folder",
	"help.by.long": `Show what each owner or group has in a folder, the most first.

A file with several names counts once, for its owner. The names of owners come
from /etc/passwd and /etc/group, and then from getent, which knows the users of
a directory such as LDAP; an owner without a name is shown by its number.`,
	"help.by.example": `  duxt by owner /home
  duxt by group -x --json /srv`,

	"help.check.short": "Compare folders with a limit, for scripts",
	"help.check.long": `Compare folders with a limit, for scripts.

The exit code is 0 when every folder is within the limit, 3 when one is over it
or has less on tape only than --min-tape asks for, and 1 when part of a folder
could not be read and the rest is within the limit. Off GPFS, what is on tape
only is the holes of sparse files.`,
	"help.check.example": `  duxt check --max=500G /data || mail -s 'disk' admin < /dev/null
  duxt check --min-tape=80 /gpfs/archive`,
	"help.check.max":      "the limit, a `size` like 500G or 1.5T",
	"help.check.apparent": "compare the length of the files, not the space on disk",
	"help.check.min-tape": "the least share of the length on tape only, a `percent` like 80 (off GPFS: holes of sparse files)",

	"help.tape.short": "Show what of a folder is on tape, on GPFS with Storage Archive",
	"help.tape.long": `Show what of a folder is on tape, on IBM Storage Scale (GPFS) with IBM
Storage Archive. For each entry right in the folder: its space on the disk, its
length, and what of that length has no space on the disk, which is on tape only.
On another filesystem that is the holes of sparse files.

With mmlsattr, a few files of each entry are asked about: M is on tape only, P
on the disk and on tape, R on the disk only. The space of P files can be given
back without a copy: --punch writes a script that does so with mmapplypolicy,
for root to run on a node of Storage Archive. duxt does not run it.`,
	"help.tape.example": `  duxt tape /gpfs/archive
  duxt tape --resident --sample 50 /gpfs/archive
  duxt tape --tasks-cmd "ssh tape1 eeadm task list" /gpfs/archive
  duxt tape --punch stub.sh --pool pool1@lib1 --older-than 90d /gpfs/archive`,
	"help.tape.sample":    "ask about up to `n` files of each entry (default %d)",
	"help.tape.resident":  "show only the entries with files on the disk only",
	"help.tape.tasks":     "show the tasks of Storage Archive that run, from eeadm task list",
	"help.tape.tasks-cmd": "the `command` that prints eeadm task list, such as one through ssh (default $DUXT_EE_TASKS_CMD, else eeadm)",
	"help.tape.punch":     "write a script into a new `file` that gives back the disk space of the P files",
	"help.tape.pool":      "the tape `pools` of the script, as pool@library, with commas between several",

	"help.doctor.short": "Show what duxt can see of a folder, and how fast its filesystem answers",
	"help.doctor.long": `Show what duxt can see of a folder: its filesystem and how full it is, whether
the filesystem records when files are made, which duxt grew needs, whether
duxt now can watch it, the scans saved of it, and how fast the filesystem
answers about the folder's names.`,
	"help.doctor.example": `  duxt doctor /data
  duxt doctor --json /data`,

	"help.browse.short": "Open the screen: the folders by size, with what grew lately",
	"help.browse.long": `Open the screen: the folders by size, with what each grew lately, how fast
the disk fills, and what grows it now. duxt with no folder in a terminal opens
it too.

The screen stays on the disk the folder is on, as du -x does: its free space and
how fast it fills are that disk's.`,
	"help.browse.example": `  duxt browse /
  duxt browse --cross-file-system /data
  duxt browse --demo`,
	"help.browse.cross":     "go into the other filesystems mounted inside too, as du does",
	"help.browse.demo":      "open it on a made-up server's /srv, to try it: nothing of this computer is read or deleted",
	"help.browse.read-only": "take the keys away that delete",
	"help.browse.theme":     "the `name` of the colors, dark or light (default: what the terminal says)",

	// What is wrong with a command line.
	"help.delete.short": "Delete folders and files, after showing what goes",
	"help.delete.long": `Delete folders and files, after showing what goes.

Each one is measured first. The list has its size, what comes back when it is
gone, when anything in it was last written to, and the programs that use it.
Nothing is deleted until you type yes. Ctrl-C stops it, and what was deleted
until then stays deleted: there is no undo.

Folders that the system needs, your home folder and folders with another
filesystem mounted in them are refused. Links are deleted and not followed.`,
	"help.delete.example": `  duxt delete node_modules             show it, and ask
  duxt delete -n /data/*/cache         show only
  duxt delete --yes /data/old          for scripts: do not ask`,
	"help.delete.dry":    "show what would be deleted, and delete nothing",
	"help.delete.yes":    "do not ask; delete nothing unless all of it can go",
	"help.delete.json":   "write JSON; needs --yes or --dry-run",
	"help.delete.errors": "list everything that could not be deleted",
	"usage.delete-what":  "delete needs the path of a folder or a file",
	"usage.delete-both":  "only one of --dry-run and --yes",
	"usage.delete-named": "a file here has the name --yes, and * gives it as the option; ./* does not",
	"usage.delete-json":  "--json does not ask, so it needs --yes or --dry-run",
	"usage.delete-ask":   "delete asks in a terminal only; --yes deletes without asking, and --dry-run shows what would go",

	"usage.try":           "Try '%s --help'.",
	"usage.no-option":     "there is no option %s",
	"usage.no-command":    "there is no command %s",
	"usage.no-option-of":  "%s has no option %s; a folder named %s is ./%s",
	"usage.needs-value":   "%s needs a value",
	"usage.bad-value":     "%s: %v",
	"usage.no-value":      "takes no value",
	"usage.no-words":      "version takes nothing after it",
	"usage.formats":       "only one of %s",
	"usage.summarize-all": "-s shows only the folders given, and -a every file",
	"usage.summarize-d":   "-s is -d 0, not -d %s",
	"usage.total":         "--total is for du's lines only",
	"usage.jobs":          "-j is a number of jobs above 0",
	"usage.left-out":      "%s is left out by --exclude, so there is nothing to measure",
	"usage.empty-name":    "a folder with an empty name",
	"usage.empty-file":    "a file with an empty name",
	"usage.one-folder":    "%s takes one folder",
	"usage.sample":        "--sample takes a number of files, 0 or more",
	"usage.punch-exclude": "--punch writes a policy for all of the folder, and takes no --exclude",
	"usage.punch-folder":  "--punch writes a policy for a folder, and %s is a file",
	"usage.pool":          "--punch needs --pool with the tape pools, like pool1@lib1 or pool1@lib1,pool2@lib2",
	"usage.pool-alone":    "--pool is for --punch",
	"usage.resident":      "--resident needs mmlsattr and a sample of at least one file",
	"usage.by":            "by takes owner or group, like duxt by owner /home",
	"usage.theme":         "--theme is dark or light",
	"usage.cross":         "-x and --cross-file-system say the opposite",
	"usage.snapshot":      "--keys goes with --snapshot",
	"usage.demo":          "--demo shows a made-up /srv, and takes no other folder",
	"usage.frame":         "--snapshot is a size like 120x32",
	"usage.file":          "%s is a file; duxt %s writes its size",
	"usage.from-since":    "only one of --from and --since",
	"usage.to":            "--to needs --from",
	"usage.to-folder":     "--to compares two saved scans and takes no folder",
	"usage.for":           "--for is a second at least, like 5s",
	"usage.max":           "check needs a limit: --max=SIZE or --min-tape=PERCENT",
	"usage.percent":       "not a share: use a percent from 0 to 100, like 80",
	"usage.size":          "not a size: use a number like 4096, 500M or 1.5T",
	"usage.size-large":    "a size too large for a number",
	"usage.depth":         "not a depth: use 0 or a number above",
	"usage.minus-zero":    "-0 shows nothing",
	"usage.length":        "not a length of time: use one like 30s, 5m or 2h",
	"usage.back":          "not a length of time: use one like 90m, 36h, 7d, 2w or 1y",
	"usage.back-none":     "a length of time above 0, like 90m, 36h, 7d, 2w or 1y",
	"usage.time":          "not a time: use one like 7d or 36h, or a date like 2026-12-01",
	"usage.future":        "is in the future",
	"usage.1970":          "is before 1970",

	// What a command cannot do.
	"error.no-terminal":      "the screen needs a terminal; duxt with a folder writes the same as lines",
	"error.no-terminal-demo": "the screen needs a terminal, as docker run -it gives one",
	"error.no-saved":         "no saved scan of %s; duxt save %s makes one",
	"error.no-earlier":       "no scan of %s saved at %s or before; the oldest is from %s",
	"error.link":             "%s is a link, and the saved scan is of the link itself, as version 0.1.0 saved it; duxt save %s makes one of what it leads to",
	"error.damaged":          "%s: not a saved scan, or a damaged one",
	"error.version":          "%s: a saved scan of version %d, which this duxt cannot read",
	"error.stopped":          "not measured: the scan was stopped",
	"error.no-eeadm":         "eeadm is not in PATH or /opt/ibm/ltfsee/bin, and --tasks-cmd or DUXT_EE_TASKS_CMD can name a command that runs it elsewhere",
	"error.tasks-late":       "eeadm task list did not end within %s seconds",
	"error.tasks-stopped":    "eeadm task list was stopped before it answered",
	"error.punch-exists":     "%s is there already, and the script goes into a new file",
}

var helpKo = map[string]string{
	"help.usage":        "쓰는 법:",
	"help.commands":     "명령:",
	"help.options":      "옵션:",
	"help.examples":     "예:",
	"help.more":         "명령마다 \"duxt 명령 --help\"에 설명이 더 있습니다. 명령과 이름이 같은 폴더는 ./이름으로 적습니다.",
	"help.flag":         "이 도움말 보기",
	"help.help":         "명령의 도움말 보기",
	"help.version":      "버전 보기",
	"help.version-flag": "버전 보기",

	"help.root.short": "디스크를 채우는 것 보기",
	"help.root.long": `디스크를 채우는 것을 보여 줍니다.

터미널에서 duxt만 치면 지금 폴더를 화면으로 열고, 폴더를 주면 그 안에 있는 것을
큰 순서로 보여 줍니다. du의 출력 옵션을 하나라도 주거나 파일이나 프로그램으로
보내면 du와 같은 줄을 씁니다.`,
	"help.root.example": `  duxt                    지금 폴더를 화면으로
  duxt /data              /data 안에 있는 것, 큰 순서로
  duxt -x /               안에 마운트된 다른 디스크를 뺀 루트 디스크
  duxt -sh /data/*        du -sh와 같음
  duxt --json /data       프로그램에 줄 모든 폴더
  duxt check --max=500G /data`,
	"help.all":         "폴더와 함께 파일도 보기",
	"help.summarize":   "지정한 폴더만 보기",
	"help.depth":       "이 깊이(`depth`)까지의 폴더 보기. 0은 -s와 같음",
	"help.total":       "지정한 폴더의 합계. 겹치는 것은 한 번만 셈",
	"help.human":       "크기를 4.0K, 13G처럼 쓰기",
	"help.si":          "위와 같되 1000 단위로 쓰기",
	"help.kilobytes":   "크기를 1K 블록 수로 쓰기(기본값)",
	"help.megabytes":   "크기를 1M 블록 수로 쓰기",
	"help.bytes":       "--apparent-size --block-size=1과 같음",
	"help.block":       "크기를 이 크기(`size`)의 블록 수로 쓰기. 예: 4096, 1M",
	"help.apparent":    "디스크 공간 대신 파일 길이 보기",
	"help.inodes":      "파일과 폴더의 수 보기",
	"help.threshold":   "이 크기(`size`) 이상인 폴더만 보기. 앞에 -를 붙이면 이하",
	"help.null":        "줄 끝에 줄바꿈 대신 0 바이트 쓰기",
	"help.json-each":   "JSON으로 쓰기. 지정한 폴더마다 객체 하나",
	"help.json":        "JSON으로 쓰기",
	"help.csv":         "CSV로 쓰기",
	"help.prom":        "지정한 폴더나 -d 깊이까지를 Prometheus 지표로 쓰기",
	"help.one-fs":      "안에 마운트된 다른 파일시스템 빼기",
	"help.exclude":     "패턴(`pattern`)과 맞는 파일과 폴더 빼기",
	"help.exclude-x":   "한 줄에 하나씩 적은 파일(`file`)의 패턴으로 빼기",
	"help.dereference": "링크를 주면 링크가 가리키는 것 재기",
	"help.jobs":        "폴더를 한 번에 `n`개씩 읽기(기본값 %d)",
	"help.time-limit":  "이 시간(`time`)이 지나면 멈추고 잰 데까지 보기. 예: 30s, 5m",
	"help.errors":      "읽지 못한 것 모두 보기",
	"help.gentle":      "공유 파일시스템에 부담을 덜 주기: 가장 낮은 우선순위로, 동시에 읽는 수를 줄여서(GPFS에서는 저절로 켜짐)",
	"help.no-gentle":   "GPFS에서도 제 속도로 읽기",
	"help.tape":        "테이프에만 있는 양 보기, GPFS가 아니면 희소 파일의 빈 곳(GPFS에서는 저절로 켜짐)",
	"help.no-tape":     "GPFS에서도 테이프에만 있는 양을 보이지 않기",
	"help.older-than":  "이 시점(`time`) 뒤로 읽거나 쓰지 않은 파일만 세기. 예: 90d, 90(날 수), 2026-01-01",

	"help.now.short": "폴더를 읽지 않고 지금 디스크를 채우는 것 보기",
	"help.now.long": `폴더를 읽지 않고 지금 디스크를 채우는 것을 보여 줍니다.

폴더가 있는 디스크를 잠시 지켜보고, 차는 속도, 늘어난 파일과 그 파일을 쓴
프로그램, 지웠지만 프로그램이 아직 열어 둔 파일을 알려 줍니다. 모든 프로그램이
열어 둔 파일을 1초마다 봅니다. root로 돌리면 그 사이에 만들고 쓴 파일도 모두
따라갑니다.`,
	"help.now.example": `  duxt now                  지금 폴더의 디스크를 5초 동안
  duxt now --for 1m /var
  duxt now --json /data`,
	"help.now.for": "지켜볼 시간(`time`). 예: 30s, 2m. Ctrl-C로 일찍 끝냄(기본값 5s)",

	"help.grew.short": "저장본 없이 최근에 만들거나 쓴 것 보기",
	"help.grew.long": `저장본 없이 최근에 만들거나 쓴 것을 보여 줍니다.

파일마다 만든 시각과 마지막으로 쓴 시각을 읽습니다. 기간 안에 만든 파일은 크기를
모두 셉니다. 그 기간에 쓰기가 있었던 예전 파일은 0부터 제 크기까지 늘었을 수
있어 따로 셉니다. 지운 파일은 남은 것이 없어 세지 못합니다.`,
	"help.grew.example": `  duxt grew /data              지난 하루 늘어난 것
  duxt grew --since 7d /data
  duxt grew --since 2026-12-01 --json /data`,
	"help.grew.since": "이때(`time`)부터 셈: 90m, 36h, 7d, 2w, 1y, 또는 2026-12-01 같은 날짜(기본값 1d)",
	"help.grew.depth": "--json, --csv에서 이 깊이(`depth`)까지의 폴더 보기",

	"help.save.short": "나중에 비교할 수 있게 모든 폴더의 크기 저장",
	"help.save.long": `나중에 비교할 수 있게 모든 폴더의 크기를 저장합니다.

duxt diff가 저장본을 그때의 폴더나 다른 저장본과 비교합니다. 저장본은 -o로 파일을
정하지 않으면 $XDG_STATE_HOME/duxt/saved나 ~/.local/state/duxt/saved에 둡니다.`,
	"help.save.example": `  duxt save /data
  duxt save -x -o root.duxt /`,
	"help.save.output": "이 파일(`file`)에 쓰기",

	"help.diff.short": "저장본을 지금 폴더나 다른 저장본과 비교",
	"help.diff.long": `저장본을 지금 폴더나 다른 저장본과 비교합니다.

duxt save로 저장한 것 가운데 끝까지 잰 마지막 저장본을 쓰고, --since를 주면 그때나
그 전의 마지막 저장본을 씁니다. 폴더를 지금 다시 재서 바뀐 폴더를 모두 보여 줍니다.
폴더를 만든 시각을 적는 파일시스템에서는 옮기거나 이름을 바꾼 폴더도 가려냅니다.
명령줄에서 따로 주지 않으면 저장할 때 쓴 -x와 --exclude를 그대로 씁니다.`,
	"help.diff.example": `  duxt diff /data                      마지막 저장본 이후
  duxt diff --since 7d /data           일주일 전이나 그 전 저장본 이후
  duxt diff --from root.duxt           저장본의 폴더를 지금과
  duxt diff --from old.duxt --to new.duxt`,
	"help.diff.since": "이때(`time`)나 그 전의 마지막 저장본 쓰기: 7d, 2w, 또는 2026-12-01 같은 날짜",
	"help.diff.from":  "비교를 시작할 저장본 파일(`file`)",
	"help.diff.to":    "지금 폴더 대신 비교할 저장본 파일(`file`)",

	"help.by.short": "폴더 안에서 소유자나 그룹마다 가진 크기 보기",
	"help.by.long": `폴더 안에서 소유자나 그룹마다 가진 크기를 많은 순서로 보여 줍니다.

이름이 여럿인 파일은 소유자 몫으로 한 번만 셉니다. 소유자 이름은 /etc/passwd와
/etc/group에서 찾고, 없으면 LDAP 같은 디렉터리를 아는 getent에 묻습니다. 이름이 없는
소유자는 번호로 보여 줍니다.`,
	"help.by.example": `  duxt by owner /home
  duxt by group -x --json /srv`,

	"help.check.short": "스크립트에서 쓰도록 폴더를 한도와 비교",
	"help.check.long": `스크립트에서 쓰도록 폴더를 한도와 비교합니다.

종료 코드는 모두 한도 안이면 0, 하나라도 넘거나 테이프에만 있는 비율이 --min-tape보다
적으면 3, 일부를 읽지 못했고 나머지가 한도 안이면 1입니다. GPFS가 아닌 곳에서 테이프에만
있는 양은 희소 파일의 빈 곳입니다.`,
	"help.check.example": `  duxt check --max=500G /data || mail -s 'disk' admin < /dev/null
  duxt check --min-tape=80 /gpfs/archive`,
	"help.check.max":      "한도 크기(`size`). 예: 500G, 1.5T",
	"help.check.apparent": "디스크 공간 대신 파일 길이 비교",
	"help.check.min-tape": "길이 가운데 테이프에만 있어야 하는 최소 비율(`percent`), 예: 80(GPFS가 아니면 희소 파일의 빈 곳)",

	"help.tape.short": "Storage Archive를 쓰는 GPFS에서 폴더 가운데 테이프에 있는 양 보기",
	"help.tape.long": `IBM Storage Archive를 쓰는 IBM Storage Scale(GPFS)에서 폴더 가운데 테이프에 있는
양을 봅니다. 폴더 바로 안의 항목마다 디스크 공간, 길이, 그 길이 가운데 디스크에 공간이
없어 테이프에만 있는 양을 보입니다. 다른 파일시스템에서는 희소 파일의 빈 곳입니다.

mmlsattr 명령이 있으면 항목마다 파일 몇 개를 물어봅니다. M은 테이프에만, P는 디스크와
테이프 둘 다에, R은 디스크에만 있습니다. P 파일의 디스크 공간은 복사 없이 돌려받을 수
있습니다. --punch는 그 일을 mmapplypolicy 명령으로 하는 스크립트를 씁니다. 스크립트는 root가
Storage Archive 노드에서 실행하며, duxt는 실행하지 않습니다.`,
	"help.tape.example": `  duxt tape /gpfs/archive
  duxt tape --resident --sample 50 /gpfs/archive
  duxt tape --tasks-cmd "ssh tape1 eeadm task list" /gpfs/archive
  duxt tape --punch stub.sh --pool pool1@lib1 --older-than 90d /gpfs/archive`,
	"help.tape.sample":    "항목마다 파일을 최대 `n`개 물어보기(기본값 %d)",
	"help.tape.resident":  "디스크에만 있는 파일이 있는 항목만 보기",
	"help.tape.tasks":     "실행 중인 Storage Archive 작업을 eeadm task list 명령으로 보기",
	"help.tape.tasks-cmd": "eeadm task list 대신 실행할 명령(`command`), ssh 명령 등(기본값 $DUXT_EE_TASKS_CMD, 없으면 eeadm)",
	"help.tape.punch":     "P 파일의 디스크 공간을 돌려받는 스크립트를 새 파일(`file`)로 쓰기",
	"help.tape.pool":      "스크립트의 테이프 풀(`pools`), pool@library, 여럿이면 쉼표로",

	"help.doctor.short": "폴더에서 duxt가 볼 수 있는 것과 파일시스템의 응답 속도 보기",
	"help.doctor.long": `폴더에서 duxt가 볼 수 있는 것을 보여 줍니다. 파일시스템과 찬 정도, duxt grew에
필요한 파일 만든 시각을 적는지, duxt now로 지켜볼 수 있는지, 이 폴더의 저장본, 폴더
안 이름에 파일시스템이 답하는 속도입니다.`,
	"help.doctor.example": `  duxt doctor /data
  duxt doctor --json /data`,

	"help.browse.short": "화면 열기: 폴더를 크기순으로, 최근 늘어난 것과 함께",
	"help.browse.long": `화면을 엽니다. 폴더를 크기순으로 늘어놓고, 저마다 최근에 늘어난 양, 디스크가 차는
속도, 지금 디스크를 채우는 것을 보여 줍니다. 터미널에서 폴더 없이 duxt만 쳐도
열립니다.

du -x처럼 폴더가 있는 디스크만 봅니다. 남은 공간과 차는 속도가 그 디스크의 값이기
때문입니다.`,
	"help.browse.example": `  duxt browse /
  duxt browse --cross-file-system /data
  duxt browse --demo`,
	"help.browse.cross":     "du처럼 안에 마운트된 다른 파일시스템에도 들어가기",
	"help.browse.demo":      "지어낸 서버의 /srv로 열어 써 보기(이 컴퓨터의 것은 읽지도 지우지도 않음)",
	"help.browse.read-only": "지우는 키 없애기",
	"help.browse.theme":     "화면 색(`name`): dark나 light(기본값은 터미널이 알려 주는 대로)",

	"help.delete.short": "지워질 것을 보여 준 뒤 폴더와 파일 지우기",
	"help.delete.long": `지워질 것을 보여 준 뒤 폴더와 파일을 지웁니다.

먼저 하나씩 잽니다. 크기, 지우면 돌아오는 공간, 안에서 마지막으로 쓴 때,
사용 중인 프로그램이 표에 나옵니다. yes를 입력하기 전에는 아무것도
지우지 않습니다. Ctrl-C로 멈출 수 있고, 그때까지 지운 것은 되돌릴 수 없습니다.

시스템에 필요한 폴더, 홈 폴더, 안에 다른 파일시스템이 마운트된 폴더는 지우지
않습니다. 링크는 따라가지 않고 링크만 지웁니다.`,
	"help.delete.example": `  duxt delete node_modules             보여 주고 묻기
  duxt delete -n /data/*/cache         보여 주기만
  duxt delete --yes /data/old          스크립트용: 묻지 않음`,
	"help.delete.dry":    "지워질 것을 보여 주기만 하고 지우지 않음",
	"help.delete.yes":    "묻지 않음. 하나라도 지울 수 없으면 모두 그대로 둠",
	"help.delete.json":   "JSON으로 쓰기. --yes나 --dry-run과 함께",
	"help.delete.errors": "지우지 못한 것을 모두 보여 줌",
	"usage.delete-what":  "delete 뒤에는 폴더나 파일의 경로를 적습니다",
	"usage.delete-both":  "--dry-run과 --yes 중 하나만 쓸 수 있습니다",
	"usage.delete-named": "이름이 --yes인 파일이 여기 있어 *가 그 이름을 옵션으로 넘깁니다. ./*로 적으면 파일로 읽습니다",
	"usage.delete-json":  "--json은 묻지 않으므로 --yes나 --dry-run이 있어야 합니다",
	"usage.delete-ask":   "delete는 터미널에서만 묻습니다. --yes는 묻지 않고 지우고, --dry-run은 보여 주기만 합니다",

	"usage.try":           "'%s --help'에 쓰는 법이 있습니다.",
	"usage.no-option":     "%s 옵션은 없습니다",
	"usage.no-command":    "%s 명령은 없습니다",
	"usage.no-option-of":  "%s 명령에는 %s 옵션이 없습니다. 이름이 %s인 폴더를 적는 법: ./%s",
	"usage.needs-value":   "%s에는 값이 있어야 합니다",
	"usage.bad-value":     "%s: %v",
	"usage.no-value":      "값을 받지 않습니다",
	"usage.no-words":      "version 뒤에는 아무것도 적지 않습니다",
	"usage.formats":       "%s 중 하나만 쓸 수 있습니다",
	"usage.summarize-all": "-s는 지정한 폴더만, -a는 모든 파일을 보여 주어 함께 쓸 수 없습니다",
	"usage.summarize-d":   "-s는 -d 0과 같아 -d %s 옵션과 함께 쓸 수 없습니다",
	"usage.total":         "--total은 du 줄에서만 씁니다",
	"usage.jobs":          "-j에는 0보다 큰 수를 적습니다",
	"usage.left-out":      "%s: --exclude에 걸려 잴 것이 없습니다",
	"usage.empty-name":    "폴더 이름이 비어 있습니다",
	"usage.empty-file":    "파일 이름이 비어 있습니다",
	"usage.one-folder":    "%s 명령은 폴더를 하나만 받습니다",
	"usage.sample":        "--sample에는 0 이상의 파일 수를 적습니다",
	"usage.punch-exclude": "--punch는 폴더 전체의 정책을 쓰므로 --exclude와 함께 쓰지 않습니다",
	"usage.punch-folder":  "--punch는 폴더의 정책을 씁니다. %s 경로는 파일입니다",
	"usage.pool":          "--punch에는 테이프 풀을 적은 --pool이 필요합니다. 예: pool1@lib1, pool1@lib1,pool2@lib2",
	"usage.pool-alone":    "--pool은 --punch와 함께 씁니다",
	"usage.resident":      "--resident에는 mmlsattr 명령과 파일이 하나 이상인 표본이 필요합니다",
	"usage.by":            "by 뒤에 owner나 group을 적습니다. 예: duxt by owner /home",
	"usage.theme":         "--theme은 dark나 light입니다",
	"usage.cross":         "-x와 --cross-file-system은 서로 반대입니다",
	"usage.snapshot":      "--keys는 --snapshot과 함께 씁니다",
	"usage.demo":          "--demo는 지어낸 /srv를 보여 주며 다른 폴더는 받지 않습니다",
	"usage.frame":         "--snapshot은 120x32 같은 크기입니다",
	"usage.file":          "%s: 파일입니다. 크기 보기: duxt %s",
	"usage.from-since":    "--from과 --since 중 하나만 쓸 수 있습니다",
	"usage.to":            "--to는 --from과 함께 씁니다",
	"usage.to-folder":     "--to는 저장본 둘을 비교하므로 폴더를 받지 않습니다",
	"usage.for":           "--for는 1초 이상입니다. 예: 5s",
	"usage.max":           "check에는 한도가 있어야 합니다: --max=크기 또는 --min-tape=비율",
	"usage.percent":       "비율로 읽을 수 없습니다. 0에서 100까지, 80처럼 적습니다",
	"usage.size":          "크기로 읽을 수 없습니다. 4096, 500M, 1.5T처럼 적습니다",
	"usage.size-large":    "숫자로 나타낼 수 있는 범위를 넘는 크기입니다",
	"usage.depth":         "깊이로 읽을 수 없습니다. 0 이상의 수를 적습니다",
	"usage.minus-zero":    "-0이면 보일 것이 없습니다",
	"usage.length":        "시간으로 읽을 수 없습니다. 30s, 5m, 2h처럼 적습니다",
	"usage.back":          "시간으로 읽을 수 없습니다. 90m, 36h, 7d, 2w, 1y처럼 적습니다",
	"usage.back-none":     "0보다 긴 시간을 90m, 36h, 7d, 2w, 1y처럼 적습니다",
	"usage.time":          "언제인지 읽을 수 없습니다. 7d, 36h 같은 기간이나 2026-12-01 같은 날짜로 적습니다",
	"usage.future":        "아직 오지 않은 때입니다",
	"usage.1970":          "1970년 이전입니다",

	"error.no-terminal":      "화면은 터미널에서만 열립니다. duxt에 폴더를 주면 같은 것을 줄로 씁니다",
	"error.no-terminal-demo": "화면은 터미널이 있어야 열립니다. docker run -it로 열면 터미널이 생깁니다",
	"error.no-saved":         "%s: 저장본이 없습니다. 만들기: duxt save %s",
	"error.no-earlier":       "%s: %s 또는 그 전에 저장한 것이 없습니다. 가장 오래된 저장본: %s",
	"error.link":             "%s: 링크입니다. 0.1.0에서 저장한 것이라 링크 자체의 저장본입니다. 링크가 가리키는 것을 저장하기: duxt save %s",
	"error.damaged":          "%s: 저장본이 아니거나 망가진 파일입니다",
	"error.version":          "%s: 버전 %d 저장본이라 이 duxt로는 읽을 수 없습니다",
	"error.stopped":          "재지 못함: 스캔이 중단됨",
	"error.no-eeadm":         "eeadm 명령이 PATH에도 /opt/ibm/ltfsee/bin에도 없습니다. --tasks-cmd나 DUXT_EE_TASKS_CMD로 다른 곳에서 실행하는 명령을 줄 수 있습니다",
	"error.tasks-late":       "eeadm task list 명령이 %s초 안에 끝나지 않았습니다",
	"error.tasks-stopped":    "eeadm task list 명령이 답하기 전에 멈췄습니다",
	"error.punch-exists":     "%s 파일이 이미 있습니다. 스크립트는 새 파일에 씁니다",
}
