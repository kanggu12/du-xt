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

	// duxt grew.
	"grew.since":   "Since %s (%s ago):",
	"grew.nothing": "Nothing in %s was made or written since %s (%s ago).",
	"grew.written": "WRITTEN is the size of older files written to in the period. Each grew by anything from nothing to its whole size.",
	"grew.undated": "Part of it is on a filesystem that does not record when files were made. New files there count as written.",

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

	"grew.since":   "%s 이후(%s 전부터):",
	"grew.nothing": "%s에는 %s 이후(%s 전부터) 새로 생기거나 고친 것이 없습니다.",
	"grew.written": "고친 파일은 그 기간에 다시 쓴 예전 파일의 크기입니다. 늘어난 양은 0부터 그 크기까지입니다.",
	"grew.undated": "만든 시각을 적지 않는 파일시스템이 섞여 있어, 그곳의 새 파일은 고친 파일로 셉니다.",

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
