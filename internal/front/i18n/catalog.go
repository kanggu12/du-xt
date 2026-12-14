package i18n

// en is the English catalog.
var en = map[string]string{
	// The columns of the table.
	"col.disk":     "DISK",
	"col.apparent": "LENGTH",
	"col.freed":    "FREED",
	"col.inodes":   "ITEMS",
	"col.name":     "NAME",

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
