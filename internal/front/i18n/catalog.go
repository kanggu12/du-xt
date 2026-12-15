package i18n

// en is the English catalog.
var en = map[string]string{
	// The columns of the table.
	"col.disk":     "DISK",
	"col.apparent": "LENGTH",
	"col.freed":    "FREED",
	"col.inodes":   "ITEMS",
	"col.name":     "NAME",
	"col.new":      "NEW",
	"col.written":  "WRITTEN",
	"col.now":      "NOW",
	"col.grew":     "GREW",
	"col.by":       "BY",
	"col.before":   "BEFORE",
	"col.change":   "CHANGE",
	"col.after":    "AFTER",
	"col.owner":    "OWNER",
	"col.group":    "GROUP",

	// duxt grew.
	"grew.since":   "Since %s (%s ago):",
	"grew.nothing": "Nothing in %s was made or written since %s (%s ago).",
	"grew.written": "WRITTEN is the size of older files written to in the period. Each grew by anything from nothing to its whole size.",
	"grew.undated": "Part of it is on a filesystem that does not record when files were made. New files there count as written.",

	// duxt now.
	"now.grew":        "%s grew %s in %s, %s a second.",
	"now.full":        "At that rate its %s free is full in %s.",
	"now.lasts":       "At that rate its %s free lasts more than a year.",
	"now.shrank":      "%s shrank by %s in %s.",
	"now.same":        "%s did not grow in %s.",
	"now.watching":    "watching %s: %s so far, %s left",
	"now.files":       "(%s files, %s new)",
	"now.new":         "(new)",
	"now.deleted":     "(deleted, still open)",
	"now.contained":   "(in a container)",
	"now.found":       "The files above explain %s of the %s it grew.",
	"now.found-all":   "The files above explain all of it.",
	"now.found-some":  "The files above explain %s of the %s it grew for certain, and those with ≥ can explain the rest.",
	"now.at-least":    "≥ means at least: the file was first seen during the watch, and may have grown before.",
	"now.gone":        "%s older files were deleted. What they freed is not known.",
	"now.gone.one":    "%s older file was deleted. What it freed is not known.",
	"now.refused":     "%s programs could not be looked at: those of other users.",
	"now.refused.one": "%s program could not be looked at: one of another user.",
	"now.open-only":   "Only files held open were watched (fanotify: %v). Files written and closed in between are missing.",
	"now.lost":        "The kernel dropped events, so some files made in the time are missing.",
	"now.held":        "Deleted files that programs still hold open take %s. It comes back when they close them:",

	// duxt save and duxt diff.
	"save.saved":      "Saved %s: %s folders, %s, in %s",
	"save.saved.one":  "Saved %s: %s folder, %s, in %s",
	"diff.since":      "Since the scan of %s (%s ago):",
	"diff.between":    "From the scan of %s to the scan of %s:",
	"diff.nothing":    "Nothing in %s changed.",
	"diff.options":    "The two scans counted differently, with %s and with %s, and part of the change can come from that.",
	"diff.no-options": "no options",
	"diff.moved":      "(moved from %s)",
	"diff.new":        "(new)",
	"diff.gone":       "(gone)",

	// Lengths of time.
	"time.seconds":     "%d seconds",
	"time.seconds.one": "%d second",
	"time.minutes":     "%d minutes",
	"time.minutes.one": "%d minute",
	"time.hours":       "%d hours",
	"time.hours.one":   "%d hour",
	"time.days":        "%d days",
	"time.days.one":    "%d day",
	"time.years":       "%d years",
	"time.years.one":   "%d year",

	// Below the table.
	"table.more":     "... and %s more, %s",
	"table.at-least": "≥ means at least: part of it was not read.",

	// duxt check.
	"check.over":    "%s: %s, over the limit of %s",
	"check.within":  "%s: %s, within the limit of %s",
	"check.unknown": "%s: at least %s, and the part that was not read can pass the limit of %s",

	// While a scan runs.
	"progress": "%s items, %s, %s  %s",

	// What could not be measured.
	"problem.folder":    "cannot read %s: %v",
	"problem.names":     "cannot measure %s names in %s: %v",
	"problem.names.one": "cannot measure %s name in %s: %v",
	"problem.more":      "... and %s more; --errors lists them",
	"problem.lost":      "... and %s more",
	"stopped.limit":     "%s: the time limit is over, with %s known folders not read",
	"stopped.limit.one": "%s: the time limit is over, with %s known folder not read",
	"stopped.asked":     "%s: stopped, with %s known folders not read",
	"stopped.asked.one": "%s: stopped, with %s known folder not read",
	// About folders given on the command line that it never came to.
	"unstarted.limit": "the time limit is over, with %s of the folders given not measured",
	"unstarted.asked": "stopped, with %s of the folders given not measured",

	"too-large": "%s: the sum is too large for a number",
}

// ko is the Korean catalog.
var ko = map[string]string{
	"col.disk":     "디스크",
	"col.apparent": "길이",
	"col.freed":    "지우면",
	"col.inodes":   "항목",
	"col.name":     "이름",
	"col.new":      "새 파일",
	"col.written":  "고친 파일",
	"col.now":      "지금",
	"col.grew":     "늘어난 양",
	"col.by":       "프로그램",
	"col.before":   "전",
	"col.change":   "변화",
	"col.after":    "후",
	"col.owner":    "소유자",
	"col.group":    "그룹",

	"grew.since":   "%s 이후(%s 전부터):",
	"grew.nothing": "%s에는 %s 이후(%s 전부터) 새로 생기거나 고친 것이 없습니다.",
	"grew.written": "고친 파일은 그 기간에 다시 쓴 예전 파일의 크기입니다. 늘어난 양은 0부터 그 크기까지입니다.",
	"grew.undated": "만든 시각을 적지 않는 파일시스템이 섞여 있어, 그곳의 새 파일은 고친 파일로 셉니다.",

	"now.grew":       "%s: %s 늘었습니다(%s 동안, 초당 %s).",
	"now.full":       "이대로면 남은 공간(%s)이 %s 뒤에 다 찹니다.",
	"now.lasts":      "이대로면 남은 공간(%s)이 1년 넘게 갑니다.",
	"now.shrank":     "%s: %s 줄었습니다(%s 동안).",
	"now.same":       "%s: %s 동안 늘지 않았습니다.",
	"now.watching":   "%s 지켜보는 중: 지금까지 %s, %s 남음",
	"now.files":      "(파일 %s개, 새 파일 %s개)",
	"now.new":        "(새 파일)",
	"now.deleted":    "(지웠지만 열려 있음)",
	"now.contained":  "(컨테이너 안)",
	"now.found":      "위 파일들이 %s, 디스크 전체가 %s 늘었습니다.",
	"now.found-all":  "늘어난 양은 모두 위 파일들에서 나왔습니다.",
	"now.found-some": "위 파일들이 확실히 %s, 디스크 전체가 %s 늘었습니다. 나머지는 ≥ 표시 파일에서 나왔을 수 있습니다.",
	"now.at-least":   "≥는 최소값입니다. 지켜보는 도중에 처음 본 파일이라 그 전에 늘었을 수 있습니다.",
	"now.gone":       "예전 파일 %s개가 지워졌습니다. 얼마나 비었는지는 알 수 없습니다.",
	"now.refused":    "다른 사용자의 프로그램 %s개는 볼 수 없었습니다.",
	"now.open-only":  "열려 있는 파일만 보았습니다(fanotify: %v). 그 사이에 쓰고 닫은 파일은 빠집니다.",
	"now.lost":       "커널이 알림 일부를 버려, 그동안 만든 파일 일부가 빠졌습니다.",
	"now.held":       "지웠지만 프로그램이 아직 열어 둔 파일: %s. 프로그램이 닫으면 비워집니다.",

	"save.saved":      "%s 저장함: 폴더 %s개, %s, %s",
	"diff.since":      "%s 저장본(%s 전) 이후:",
	"diff.between":    "%s 저장본에서 %s 저장본까지:",
	"diff.nothing":    "%s에서 바뀐 것이 없습니다.",
	"diff.options":    "두 저장본은 옵션이 달라(%s, %s) 그만큼 차이가 날 수 있습니다.",
	"diff.no-options": "옵션 없음",
	"diff.moved":      "(%s에서 옮김)",
	"diff.new":        "(새 폴더)",
	"diff.gone":       "(없어짐)",

	"time.seconds": "%d초",
	"time.minutes": "%d분",
	"time.hours":   "%d시간",
	"time.days":    "%d일",
	"time.years":   "%d년",

	"table.more":     "... 외 %s개, %s",
	"table.at-least": "≥는 최소값입니다. 읽지 못한 부분이 있습니다.",

	"check.over":    "%s: %s, 한도 %s 초과",
	"check.within":  "%s: %s, 한도 %s 이내",
	"check.unknown": "%s: 최소 %s, 읽지 못한 부분 때문에 한도 %s 초과 여부를 알 수 없음",

	"progress": "%s개, %s, %s  %s",

	"problem.folder": "읽을 수 없음: %s: %v",
	"problem.names":  "크기를 알 수 없는 이름 %s개: %s: %v",
	"problem.more":   "... 외 %s건, 모두 보려면 --errors",
	"problem.lost":   "... 외 %s건",
	"stopped.limit":  "%s: 시간 제한에 걸려 폴더 %s개를 읽지 못함",
	"stopped.asked":  "%s: 중단되어 폴더 %s개를 읽지 못함",

	"unstarted.limit": "시간 제한에 걸려 지정한 폴더 중 %s개를 재지 못함",
	"unstarted.asked": "중단되어 지정한 폴더 중 %s개를 재지 못함",

	"too-large": "%s: 합계가 숫자로 나타낼 수 있는 범위를 넘음",
}
